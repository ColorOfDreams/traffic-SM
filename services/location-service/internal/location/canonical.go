package location

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	sourceTimeLayout                        = "1/2/2006 15:04"
	congestionHorizontalAccuracyLimitMeters = 20.0
	congestionSpeedAccuracyLimitMPS         = 5.0
	matchingVerticalAccuracyLimitMeters     = 30.0
	maxPlausibleSpeedMPS                    = 120.0 / 3.6
)

var sourceTimeZone = time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60)

// Các header trong CSV
var csvColumns = []string{
	"driver_id",
	"t_timestamp",
	"lat",
	"lng",
	"bearing",
	"bearing_acc",
	"horizontal_acc",
	"speed",
	"speed_acc",
	"time_delta",
	"vertical_acc",
	"status",
	"vehicle_type",
	"time",
	"timestamp",
	"altitude",
	"side",
	"delta_time",
	"distance",
}

type CSVInputError struct {
	Code    string
	Message string
	Row     int
}

type CSVStats struct {
	Received                   int
	Rejected                   int
	Filtered                   int
	FilteredHorizontalAccuracy int
}

type CSVDecision struct {
	Row      int             `json:"row"`
	Decision string          `json:"decision"`
	Reason   string          `json:"reason"`
	Event    *CanonicalEvent `json:"event,omitempty"`
}

// Hàm đọc tuần tự toàn bộ CSV, input là toàn bộ CSV
func ProcessCSV(
	input io.Reader,
	handleEvent func(CanonicalEvent),
) (CSVStats, *CSVInputError) {
	return ProcessCSVWithDecisions(input, handleEvent, nil)
}

func ProcessCSVWithDecisions(
	input io.Reader,
	handleEvent func(CanonicalEvent),
	handleDecision func(CSVDecision),
) (CSVStats, *CSVInputError) {
	stats := CSVStats{}

	// Đọc header
	reader := csv.NewReader(input)
	header, err := reader.Read()
	if err != nil {
		return stats, &CSVInputError{
			Code:    "invalid_csv",
			Message: "CSV header is required",
			Row:     1,
		}
	}
	columnIndexes, headerErr := validateHeader(header)
	firstRecord := []string(nil)
	if headerErr != nil {
		if len(header) != len(csvColumns) {
			return stats, &CSVInputError{
				Code: "invalid_header", Message: headerErr.Error(), Row: 1,
			}
		}
		columnIndexes = positionalColumnIndexes()
		firstRecord = header
	}
	reader.FieldsPerRecord = -1

	processRecord := func(record []string, readErr error) {
		stats.Received++
		row := stats.Received + 1
		if readErr != nil || len(record) != len(csvColumns) {
			stats.Rejected++
			if handleDecision != nil {
				reason := "malformed_csv_row"
				if readErr != nil {
					reason = readErr.Error()
				}
				handleDecision(CSVDecision{Row: row, Decision: "rejected", Reason: reason})
			}
			return
		}
		event, parseErr := parseRecord(record, columnIndexes)
		if parseErr != nil {
			stats.Rejected++
			if handleDecision != nil {
				handleDecision(CSVDecision{Row: row, Decision: "rejected", Reason: parseErr.Error()})
			}
			return
		}
		if !event.MatchingCandidate && !event.LifecycleControl {
			stats.Filtered++
			if event.HorizontalAcc > congestionHorizontalAccuracyLimitMeters {
				stats.FilteredHorizontalAccuracy++
			}
			if handleDecision != nil {
				copyEvent := event
				handleDecision(CSVDecision{Row: row, Decision: "filtered", Reason: canonicalFilterReason(event), Event: &copyEvent})
			}
			return
		}
		if handleDecision != nil {
			copyEvent := event
			reason := "matching_candidate"
			if event.LifecycleControl {
				reason = "lifecycle_control"
			}
			handleDecision(CSVDecision{Row: row, Decision: "accepted", Reason: reason, Event: &copyEvent})
		}
		handleEvent(event)
	}
	if firstRecord != nil {
		processRecord(firstRecord, nil)
	}

	for {
		record, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		processRecord(record, readErr)
	}

	if stats.Received == 0 {
		return stats, &CSVInputError{
			Code:    "empty_csv",
			Message: "CSV must contain at least one GPS row",
		}
	}
	return stats, nil
}

func canonicalFilterReason(event CanonicalEvent) string {
	if event.Status != "IN TRIP" {
		return "status_not_in_trip"
	}
	if event.VehicleType == nil {
		return "unknown_vehicle_type"
	}
	if event.HorizontalAcc < 0 {
		return "invalid_horizontal_accuracy"
	}
	if event.HorizontalAcc > congestionHorizontalAccuracyLimitMeters {
		return "horizontal_accuracy_above_20m"
	}
	if event.SpeedAcc != nil && *event.SpeedAcc > congestionSpeedAccuracyLimitMPS {
		return "speed_accuracy_above_5mps"
	}
	if event.VerticalAcc != nil && *event.VerticalAcc > matchingVerticalAccuracyLimitMeters {
		return "vertical_accuracy_above_30m"
	}
	return "not_matching_candidate"
}

func positionalColumnIndexes() map[string]int {
	indexes := make(map[string]int, len(csvColumns))
	for index, name := range csvColumns {
		indexes[name] = index
	}
	return indexes
}

// Kiểm tra header có hợp lệ hay không có cột lạ hay thêm cột khác không, nếu hợp lệ trả về map chứa index của từng cột
func validateHeader(header []string) (map[string]int, error) {
	if len(header) != len(csvColumns) {
		return nil, fmt.Errorf("header must contain exactly %d columns", len(csvColumns))
	}

	expected := make(map[string]struct{}, len(csvColumns))
	for _, name := range csvColumns {
		expected[name] = struct{}{}
	}

	indexes := make(map[string]int, len(header))
	for index, rawName := range header {
		name := strings.TrimSpace(rawName)
		if _, ok := expected[name]; !ok {
			return nil, fmt.Errorf("unexpected column %q", name)
		}
		if _, exists := indexes[name]; exists {
			return nil, fmt.Errorf("column %q appears more than once", name)
		}
		indexes[name] = index
	}

	for _, name := range csvColumns {
		if _, ok := indexes[name]; !ok {
			return nil, fmt.Errorf("required column %q is missing", name)
		}
	}
	return indexes, nil
}

// lấy giá tị từ các record chuyển thành đúng kiểu dữ liệu validate và trả về CanonicalEvent hoặc lỗi nếu có
func parseRecord(record []string, indexes map[string]int) (CanonicalEvent, error) {
	text := func(name string) string {
		return strings.TrimSpace(record[indexes[name]])
	}

	requiredText := func(name string) (string, error) {
		value := text(name)
		if value == "" {
			return "", fmt.Errorf("%s is required", name)
		}
		return value, nil
	}

	driverID, err := requiredText("driver_id")
	if err != nil {
		return CanonicalEvent{}, err
	}
	tTimestamp, err := requiredText("t_timestamp")
	if err != nil {
		return CanonicalEvent{}, err
	}
	timeText, err := requiredText("time")
	if err != nil {
		return CanonicalEvent{}, err
	}
	timestamp := text("timestamp")

	lat, err := requiredNumber(text("lat"), "lat")
	if err != nil || lat < -90 || lat > 90 {
		return CanonicalEvent{}, fmt.Errorf("lat must be a number from -90 to 90")
	}
	lng, err := requiredNumber(text("lng"), "lng")
	if err != nil || lng < -180 || lng > 180 {
		return CanonicalEvent{}, fmt.Errorf("lng must be a number from -180 to 180")
	}
	qualityFlags := make([]string, 0, 4)
	bearing, valid := optionalSentinelNumber(text("bearing"), func(value float64) bool {
		return value >= 0 && value < 360
	})
	if !valid {
		qualityFlags = append(qualityFlags, "invalid_bearing")
	}
	bearingAcc, valid := optionalSentinelNumber(text("bearing_acc"), nonNegative)
	if !valid {
		qualityFlags = append(qualityFlags, "invalid_bearing_acc")
	}
	horizontalAcc, err := requiredNumber(text("horizontal_acc"), "horizontal_acc")
	if err != nil {
		return CanonicalEvent{}, err
	}
	horizontalAccValid := horizontalAcc >= 0
	if !horizontalAccValid {
		qualityFlags = append(qualityFlags, "invalid_horizontal_acc")
	}
	speed, valid := optionalSpeed(text("speed"))
	if !valid {
		qualityFlags = append(qualityFlags, "invalid_speed")
	}
	speedAcc, valid := optionalSentinelNumber(text("speed_acc"), nonNegative)
	if !valid {
		qualityFlags = append(qualityFlags, "invalid_speed_acc")
	}
	timeDelta, valid := optionalSentinelNumber(text("time_delta"), nonNegative)
	if !valid {
		qualityFlags = append(qualityFlags, "invalid_time_delta")
	}
	verticalAcc, valid := optionalSentinelNumber(text("vertical_acc"), nonNegative)
	if !valid {
		qualityFlags = append(qualityFlags, "invalid_vertical_acc")
	}
	altitude, valid := optionalFiniteNumber(text("altitude"))
	if !valid {
		qualityFlags = append(qualityFlags, "invalid_altitude")
	}

	status := strings.ToUpper(text("status"))
	if status == "" {
		return CanonicalEvent{}, fmt.Errorf("status is required")
	}
	var vehicleType *string
	normalizedVehicleType := strings.ToLower(text("vehicle_type"))
	switch normalizedVehicleType {
	case "car", "car_sharing", "partner", "truck", "bus":
		normalizedVehicleType = "car"
		vehicleType = &normalizedVehicleType
	case "bike", "motorbike", "motorcycle", "scooter":
		normalizedVehicleType = "bike"
		vehicleType = &normalizedVehicleType
	case "":
		return CanonicalEvent{}, fmt.Errorf("vehicle_type is required")
	default:
		qualityFlags = append(qualityFlags, "unknown_vehicle_type")
	}

	side := optionalText(text("side"))
	deltaTime, valid := optionalSentinelNumber(text("delta_time"), nonNegative)
	if !valid {
		qualityFlags = append(qualityFlags, "invalid_delta_time")
	}
	distance, valid := optionalSentinelNumber(text("distance"), nonNegative)
	if !valid {
		qualityFlags = append(qualityFlags, "invalid_distance")
	}
	recordedAt, err := parseRecordedAt(timeText, tTimestamp)
	if err != nil {
		return CanonicalEvent{}, err
	}
	lifecycleControl := vehicleType != nil && status == "ONLINE"
	matchingCandidate := vehicleType != nil &&
		status == "IN TRIP" &&
		horizontalAccValid && horizontalAcc <= congestionHorizontalAccuracyLimitMeters &&
		(speedAcc == nil || *speedAcc <= congestionSpeedAccuracyLimitMPS) &&
		(verticalAcc == nil || *verticalAcc <= matchingVerticalAccuracyLimitMeters)
	speedObservationCandidate := status == "IN TRIP" &&
		matchingCandidate &&
		speed != nil &&
		speedAcc != nil && *speedAcc <= congestionSpeedAccuracyLimitMPS &&
		horizontalAcc < congestionHorizontalAccuracyLimitMeters

	return CanonicalEvent{
		DriverID:                  driverID,
		TTimestamp:                tTimestamp,
		Latitude:                  lat,
		Longitude:                 lng,
		Bearing:                   bearing,
		BearingAcc:                bearingAcc,
		HorizontalAcc:             horizontalAcc,
		Speed:                     speed,
		SpeedAcc:                  speedAcc,
		TimeDelta:                 timeDelta,
		VerticalAcc:               verticalAcc,
		Status:                    status,
		VehicleType:               vehicleType,
		Time:                      timeText,
		Timestamp:                 timestamp,
		Altitude:                  altitude,
		Side:                      side,
		DeltaTime:                 deltaTime,
		Distance:                  distance,
		RecordedAt:                recordedAt,
		MatchingCandidate:         matchingCandidate,
		LifecycleControl:          lifecycleControl,
		SpeedObservationCandidate: speedObservationCandidate,
		QualityFlags:              qualityFlags,
	}, nil
}

func parseRecordedAt(dateTime string, traceTimestamp string) (time.Time, error) {
	base, err := time.ParseInLocation(sourceTimeLayout, dateTime, sourceTimeZone)
	if err != nil {
		return time.Time{}, fmt.Errorf("time %q is invalid: %w", dateTime, err)
	}

	parts := strings.Split(traceTimestamp, ":")
	if len(parts) != 2 {
		return time.Time{}, fmt.Errorf("t_timestamp %q must use MM:SS.s format", traceTimestamp)
	}
	minute, err := strconv.Atoi(parts[0])
	if err != nil || minute < 0 || minute >= 60 {
		return time.Time{}, fmt.Errorf("t_timestamp %q contains an invalid minute", traceTimestamp)
	}
	minuteOffset := time.Duration(0)
	if minute != base.Minute() {
		if minute != (base.Minute()+1)%60 {
			return time.Time{}, fmt.Errorf(
				"t_timestamp minute %d must equal time minute %d or advance it by one minute",
				minute, base.Minute(),
			)
		}
		minuteOffset = time.Minute
	}
	seconds, err := strconv.ParseFloat(parts[1], 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 || seconds >= 60 {
		return time.Time{}, fmt.Errorf("t_timestamp %q contains invalid seconds", traceTimestamp)
	}

	milliseconds := math.Round(seconds * 1000)
	return base.Add(minuteOffset + time.Duration(milliseconds)*time.Millisecond).UTC(), nil
}

func requiredNumber(value string, name string) (float64, error) {
	if value == "" {
		return 0, fmt.Errorf("%s is required", name)
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, fmt.Errorf("%s must be a finite number", name)
	}
	return number, nil
}

func nonNegativeNumber(value string, name string) (float64, error) {
	number, err := requiredNumber(value, name)
	if err != nil {
		return 0, err
	}
	if number < 0 {
		return 0, fmt.Errorf("%s must not be negative", name)
	}
	return number, nil
}

func optionalNonNegativeNumber(value string, name string) (*float64, error) {
	if value == "" {
		return nil, nil
	}
	number, err := nonNegativeNumber(value, name)
	if err != nil {
		return nil, err
	}
	return &number, nil
}

func optionalSentinelNumber(value string, accept func(float64) bool) (*float64, bool) {
	if value == "" {
		return nil, true
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return nil, false
	}
	if number == -1 {
		return nil, true
	}
	if !accept(number) {
		return nil, false
	}
	return &number, true
}

func optionalSpeed(value string) (*float64, bool) {
	if value == "" || value == "-1" {
		return nil, true
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) ||
		number < 0 || number > maxPlausibleSpeedMPS {
		return nil, false
	}
	return &number, true
}

func optionalFiniteNumber(value string) (*float64, bool) {
	if value == "" {
		return nil, true
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return nil, false
	}
	return &number, true
}

func nonNegative(value float64) bool {
	return value >= 0
}

func optionalText(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
