// gps-replayer phát lại file CSV GPS vào topic Kafka gps.raw để mô phỏng
// luồng dữ liệu thời gian thực.
//
// Mặc định timestamp được dời để dòng đầu tiên rơi vào "bây giờ", giữ nguyên
// khoảng cách giữa các dòng. --speed chỉ đổi tốc độ phát; dùng --speed=1 cho
// demo tắc nghẽn thực tế, lớn hơn 1 để thử tải.
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/stream"
)

var sourceZone = time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60)

type config struct {
	input      string
	brokers    []string
	topic      string
	speed      float64
	loop       bool
	rebase     bool
	maxDrivers int
	maxRows    int
}

type row struct {
	driverID string
	at       time.Time
	payload  gps.RequestPayload
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	var cfg config
	var brokers string
	flag.StringVar(&cfg.input, "input", "/data/fake_gps.csv", "đường dẫn file CSV")
	flag.StringVar(&brokers, "brokers", "kafka:29092", "danh sách Kafka broker, ngăn cách bằng dấu phẩy")
	flag.StringVar(&cfg.topic, "topic", "gps.raw", "topic đích")
	flag.Float64Var(&cfg.speed, "speed", 1, "hệ số tốc độ phát (1 = thời gian thực)")
	flag.BoolVar(&cfg.loop, "loop", false, "phát lặp lại khi hết file")
	flag.BoolVar(&cfg.rebase, "rebase", true, "dời timestamp để dòng đầu tiên là bây giờ")
	flag.IntVar(&cfg.maxDrivers, "max-drivers", 0, "chỉ phát N tài xế đầu tiên; 0 là tất cả")
	flag.IntVar(&cfg.maxRows, "max-rows", 0, "chỉ phát N dòng đầu; 0 là tất cả")
	flag.Parse()

	cfg.brokers = splitNonEmpty(brokers)
	if len(cfg.brokers) == 0 {
		return errors.New("-brokers is required")
	}
	if cfg.speed <= 0 || math.IsNaN(cfg.speed) || math.IsInf(cfg.speed, 0) {
		return errors.New("-speed must be a positive number")
	}

	rows, err := readRows(cfg)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return errors.New("CSV has no usable rows")
	}
	slog.Info("loaded CSV", "rows", len(rows), "span", rows[len(rows)-1].at.Sub(rows[0].at))

	publisher, err := stream.NewKafkaPublisher(cfg.brokers)
	if err != nil {
		return err
	}
	defer publisher.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return replay(ctx, cfg, rows, publisher)
}

func replay(ctx context.Context, cfg config, rows []row, publisher stream.Publisher) error {
	span := rows[len(rows)-1].at.Sub(rows[0].at)
	var sent int
	reportAt := time.Now()

	for cycle := 0; ; cycle++ {
		// Mỗi vòng lặp dời thêm một khoảng bằng độ dài file + 10s để thời gian luôn tăng.
		cycleOffset := time.Duration(cycle) * (span + 10*time.Second)
		started := time.Now()
		var rebaseShift time.Duration
		if cfg.rebase {
			rebaseShift = started.Sub(rows[0].at) + cycleOffset
		}

		for index := 0; index < len(rows); {
			due := started.Add(time.Duration(float64(rows[index].at.Sub(rows[0].at)) / cfg.speed))
			if wait := time.Until(due); wait > 0 {
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(wait):
				}
			}

			// Gom mọi dòng đã đến hạn vào một lần ghi Kafka.
			var batch []stream.Message
			now := time.Now()
			for index < len(rows) {
				candidateDue := started.Add(time.Duration(float64(rows[index].at.Sub(rows[0].at)) / cfg.speed))
				if candidateDue.After(now) || len(batch) >= 1000 {
					break
				}
				message, err := encode(cfg.topic, rows[index], rebaseShift, cfg.rebase)
				if err != nil {
					return err
				}
				batch = append(batch, message)
				index++
			}
			if len(batch) == 0 {
				continue
			}
			if err := publisher.Publish(ctx, batch...); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return fmt.Errorf("publish to %s: %w", cfg.topic, err)
			}
			sent += len(batch)
			if time.Since(reportAt) >= 5*time.Second {
				slog.Info("replaying", "sent", sent, "cycle", cycle, "progress", fmt.Sprintf("%d/%d", index, len(rows)))
				reportAt = time.Now()
			}
		}
		if !cfg.loop {
			slog.Info("replay finished", "sent", sent)
			return nil
		}
	}
}

// encode dời thời gian (nếu cần) và đóng gói một dòng thành message JSON.
func encode(topic string, item row, shift time.Duration, rebase bool) (stream.Message, error) {
	payload := item.payload
	if rebase {
		shifted := item.at.Add(shift).In(sourceZone)
		unix := float64(shifted.UnixMilli()) / 1000
		payload.Timestamp = &unix
		payload.Time = fmt.Sprintf(
			"%d/%d/%d %d:%02d",
			shifted.Month(), shifted.Day(), shifted.Year(), shifted.Hour(), shifted.Minute(),
		)
		// Cắt (không làm tròn) về phần mười giây để 59.96 không thành "60.0".
		payload.TTimestamp = fmt.Sprintf(
			"%02d:%02d.%d",
			shifted.Minute(),
			shifted.Second(),
			shifted.Nanosecond()/100_000_000,
		)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return stream.Message{}, fmt.Errorf("encode payload: %w", err)
	}
	return stream.Message{Topic: topic, Key: []byte(item.driverID), Value: encoded}, nil
}

func readRows(cfg config) ([]row, error) {
	file, err := os.Open(cfg.input)
	if err != nil {
		return nil, fmt.Errorf("open CSV: %w", err)
	}
	defer file.Close()

	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read CSV header: %w", err)
	}
	columns := make(map[string]int, len(header))
	for index, name := range header {
		columns[strings.TrimSpace(name)] = index
	}
	for _, name := range []string{"driver_id", "t_timestamp", "time", "timestamp", "lat", "lng"} {
		if _, ok := columns[name]; !ok {
			return nil, fmt.Errorf("CSV is missing required column %q", name)
		}
	}

	var rows []row
	drivers := make(map[string]struct{})
	for line := 2; ; line++ {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		item, err := parseRow(record, columns)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if _, known := drivers[item.driverID]; !known {
			if cfg.maxDrivers > 0 && len(drivers) >= cfg.maxDrivers {
				continue
			}
			drivers[item.driverID] = struct{}{}
		}
		rows = append(rows, item)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].at.Before(rows[j].at) })
	if cfg.maxRows > 0 && len(rows) > cfg.maxRows {
		rows = rows[:cfg.maxRows]
	}
	return rows, nil
}

func parseRow(record []string, columns map[string]int) (row, error) {
	text := func(name string) string {
		index, ok := columns[name]
		if !ok || index >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[index])
	}
	number := func(name string) (*float64, error) {
		value := text(name)
		if value == "" {
			return nil, nil
		}
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil, fmt.Errorf("column %s: %w", name, err)
		}
		return &parsed, nil
	}

	payload := gps.RequestPayload{
		DriverID:    text("driver_id"),
		TTimestamp:  text("t_timestamp"),
		Status:      text("status"),
		VehicleType: text("vehicle_type"),
		Time:        text("time"),
	}
	targets := []struct {
		name string
		dest **float64
	}{
		{"lat", &payload.Lat}, {"lng", &payload.Lng}, {"bearing", &payload.Bearing},
		{"bearing_acc", &payload.BearingAcc}, {"horizontal_acc", &payload.HorizontalAcc},
		{"speed", &payload.Speed}, {"speed_acc", &payload.SpeedAcc},
		{"time_delta", &payload.TimeDelta}, {"vertical_acc", &payload.VerticalAcc},
		{"timestamp", &payload.Timestamp}, {"altitude", &payload.Altitude},
		{"delta_time", &payload.DeltaTime}, {"distance", &payload.Distance},
	}
	for _, target := range targets {
		value, err := number(target.name)
		if err != nil {
			return row{}, err
		}
		*target.dest = value
	}
	if side := text("side"); side != "" {
		payload.Side = &side
	}
	if payload.DriverID == "" || payload.Timestamp == nil {
		return row{}, errors.New("driver_id and timestamp are required")
	}

	seconds, fraction := math.Modf(*payload.Timestamp)
	return row{
		driverID: payload.DriverID,
		at:       time.Unix(int64(seconds), int64(fraction*1e9)).UTC(),
		payload:  payload,
	}, nil
}

func splitNonEmpty(value string) []string {
	var values []string
	for _, item := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			values = append(values, trimmed)
		}
	}
	return values
}
