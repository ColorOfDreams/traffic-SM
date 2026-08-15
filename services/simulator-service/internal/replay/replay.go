package replay

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

const SourceTimeLayout = "1/2/2006 15:04"

var Header = []string{
	"driver_id", "t_timestamp", "lat", "lng", "bearing", "bearing_acc",
	"horizontal_acc", "speed", "speed_acc", "time_delta", "vertical_acc",
	"status", "vehicle_type", "time", "timestamp", "altitude", "side",
	"delta_time", "distance",
}

var vietnamTime = time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60)

type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

type Config struct {
	Paths     []string
	TargetURL string
	Client    HTTPClient
	Now       func() time.Time
}

type Options struct {
	RunID       string
	SourceStart time.Time
	Duration    time.Duration
}

type Progress struct {
	SourceRows            int       `json:"source_rows"`
	DuplicateRows         int       `json:"duplicate_rows"`
	MalformedRows         int       `json:"malformed_rows"`
	SelectedRows          int       `json:"selected_rows"`
	SentRows              int       `json:"sent_rows"`
	AcceptedRequests      int       `json:"accepted_requests"`
	PublishedRows         int       `json:"published_rows"`
	CanonicalRejectedRows int       `json:"canonical_rejected_rows"`
	FilteredRows          int       `json:"filtered_rows"`
	PublishFailedRows     int       `json:"publish_failed_rows"`
	RejectedRequests      int       `json:"rejected_requests"`
	FailedRows            int       `json:"failed_rows"`
	OriginalDrivers       int       `json:"original_drivers"`
	CurrentSourceTime     time.Time `json:"current_source_time,omitempty"`
	MaxScheduleLagMS      int64     `json:"max_schedule_lag_ms"`
}

type event struct {
	at     time.Time
	record []string
}

func Run(ctx context.Context, config Config, options Options, update func(Progress)) (Progress, error) {
	if len(config.Paths) == 0 {
		return Progress{}, errors.New("at least one replay source path is required")
	}
	if strings.TrimSpace(config.TargetURL) == "" {
		return Progress{}, errors.New("replay target URL is required")
	}
	if config.Client == nil {
		config.Client = &http.Client{Timeout: 10 * time.Second}
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	if options.Duration <= 0 {
		return Progress{}, errors.New("replay duration must be positive")
	}

	events, progress, err := load(config.Paths, options.SourceStart, options.SourceStart.Add(options.Duration))
	if err != nil {
		return progress, err
	}
	if len(events) == 0 {
		return progress, errors.New("no source rows exist in the selected time range")
	}
	if update != nil {
		update(progress)
	}

	replayStart := config.Now().UTC()
	for _, item := range events {
		due := replayStart.Add(item.at.Sub(options.SourceStart))
		if err := waitUntil(ctx, config.Now, due); err != nil {
			return progress, err
		}
		lag := config.Now().UTC().Sub(due).Milliseconds()
		if lag > progress.MaxScheduleLagMS {
			progress.MaxScheduleLagMS = lag
		}
		row := shiftedRecord(item.record, options.RunID, replayStart.Add(item.at.Sub(options.SourceStart)))
		status, locationResult, sendErr := send(ctx, config.Client, config.TargetURL, row)
		progress.SentRows++
		progress.CurrentSourceTime = item.at
		progress.PublishedRows += locationResult.Published
		progress.CanonicalRejectedRows += locationResult.Rejected
		progress.FilteredRows += locationResult.Filtered
		progress.PublishFailedRows += locationResult.PublishFailed
		switch {
		case sendErr != nil:
			progress.FailedRows++
		case status >= 200 && status < 300:
			progress.AcceptedRequests++
		default:
			progress.RejectedRequests++
		}
		if update != nil {
			update(progress)
		}
	}
	return progress, nil
}

func load(paths []string, start, end time.Time) ([]event, Progress, error) {
	var result []event
	progress := Progress{}
	seen := make(map[string]struct{})
	drivers := make(map[string]struct{})
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			return nil, progress, fmt.Errorf("open replay source %s: %w", path, err)
		}
		reader := csv.NewReader(file)
		reader.FieldsPerRecord = -1
		first, readErr := reader.Read()
		if readErr != nil {
			_ = file.Close()
			return nil, progress, fmt.Errorf("read replay source %s: %w", path, readErr)
		}
		pending := first
		if equalHeader(first) {
			pending = nil
		}
		for {
			var record []string
			if pending != nil {
				record, pending = pending, nil
			} else {
				record, readErr = reader.Read()
				if errors.Is(readErr, io.EOF) {
					break
				}
			}
			progress.SourceRows++
			if readErr != nil || len(record) != len(Header) {
				progress.MalformedRows++
				continue
			}
			at, parseErr := parseRecordedAt(record[13], record[1])
			if parseErr != nil {
				progress.MalformedRows++
				continue
			}
			key := strings.Join([]string{record[0], at.Format(time.RFC3339Nano), record[2], record[3]}, "\x00")
			if _, exists := seen[key]; exists {
				progress.DuplicateRows++
				continue
			}
			seen[key] = struct{}{}
			if at.Before(start) || !at.Before(end) {
				continue
			}
			copyRecord := append([]string(nil), record...)
			result = append(result, event{at: at, record: copyRecord})
			drivers[strings.TrimSpace(record[0])] = struct{}{}
		}
		if err := file.Close(); err != nil {
			return nil, progress, fmt.Errorf("close replay source %s: %w", path, err)
		}
	}
	sort.SliceStable(result, func(left, right int) bool { return result[left].at.Before(result[right].at) })
	progress.SelectedRows = len(result)
	progress.OriginalDrivers = len(drivers)
	return result, progress, nil
}

func parseRecordedAt(dateAndMinute, traceTimestamp string) (time.Time, error) {
	base, err := time.ParseInLocation(SourceTimeLayout, strings.TrimSpace(dateAndMinute), vietnamTime)
	if err != nil {
		return time.Time{}, err
	}
	parts := strings.Split(strings.TrimSpace(traceTimestamp), ":")
	if len(parts) != 2 {
		return time.Time{}, errors.New("invalid t_timestamp")
	}
	minute, err := strconv.Atoi(parts[0])
	if err != nil || minute < 0 || minute >= 60 {
		return time.Time{}, errors.New("invalid t_timestamp minute")
	}
	seconds, err := strconv.ParseFloat(parts[1], 64)
	if err != nil || seconds < 0 || seconds >= 60 {
		return time.Time{}, errors.New("invalid t_timestamp seconds")
	}
	minuteOffset := time.Duration(0)
	if minute != base.Minute() {
		if minute != (base.Minute()+1)%60 {
			return time.Time{}, errors.New("t_timestamp minute does not match time")
		}
		minuteOffset = time.Minute
	}
	return base.Add(minuteOffset + time.Duration(seconds*1000+0.5)*time.Millisecond), nil
}

func shiftedRecord(source []string, runID string, recordedAt time.Time) []string {
	result := append([]string(nil), source...)
	local := recordedAt.In(vietnamTime)
	seconds := float64(local.Second()) + float64(local.Nanosecond())/float64(time.Second)
	result[0] = "replay-" + runID + "-" + strings.TrimSpace(source[0])
	result[1] = fmt.Sprintf("%02d:%06.3f", local.Minute(), seconds)
	result[13] = local.Format(SourceTimeLayout)
	result[14] = strconv.FormatInt(local.UnixMilli(), 10)
	return result
}

type locationResponse struct {
	Published     int `json:"published"`
	Rejected      int `json:"rejected"`
	Filtered      int `json:"filtered"`
	PublishFailed int `json:"publish_failed"`
}

func send(ctx context.Context, client HTTPClient, targetURL string, row []string) (int, locationResponse, error) {
	var body bytes.Buffer
	writer := csv.NewWriter(&body)
	if err := writer.Write(Header); err != nil {
		return 0, locationResponse{}, err
	}
	if err := writer.Write(row); err != nil {
		return 0, locationResponse{}, err
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return 0, locationResponse{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, &body)
	if err != nil {
		return 0, locationResponse{}, err
	}
	request.Header.Set("Content-Type", "text/csv")
	response, err := client.Do(request)
	if err != nil {
		return 0, locationResponse{}, err
	}
	defer response.Body.Close()
	var result locationResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil && response.StatusCode >= 200 && response.StatusCode < 300 {
		return response.StatusCode, locationResponse{}, fmt.Errorf("decode location response: %w", err)
	}
	return response.StatusCode, result, nil
}

func waitUntil(ctx context.Context, now func() time.Time, due time.Time) error {
	delay := due.Sub(now().UTC())
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func equalHeader(record []string) bool {
	if len(record) != len(Header) {
		return false
	}
	for index := range Header {
		if strings.TrimSpace(record[index]) != Header[index] {
			return false
		}
	}
	return true
}
