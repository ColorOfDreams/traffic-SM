package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

const maxTrafficQueryKeys = 2000

func trafficQuery(config Config) http.HandlerFunc {
	return func(responseWriter http.ResponseWriter, request *http.Request) {
		if config.Store == nil || strings.TrimSpace(config.GraphVersion) == "" {
			writeJSON(responseWriter, http.StatusServiceUnavailable, ErrorResponse{
				Code: "traffic_unavailable", Message: "traffic storage is not configured",
			})
			return
		}

		request.Body = http.MaxBytesReader(responseWriter, request.Body, 1<<20)
		decoder := json.NewDecoder(request.Body)
		decoder.DisallowUnknownFields()
		var input TrafficQueryRequest
		if err := decoder.Decode(&input); err != nil {
			writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{
				Code: "invalid_request", Message: "request body must be valid traffic query JSON: " + err.Error(),
			})
			return
		}

		city := strings.ToLower(strings.TrimSpace(input.City))
		if city == "" {
			city = config.DefaultCity
		}
		collection, ok := config.Collections[city]
		if !ok || collection == "" {
			writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{
				Code: "invalid_city", Message: "city must be hanoi or hochiminh",
			})
			return
		}
		vehicleType := strings.ToLower(strings.TrimSpace(input.VehicleType))
		if vehicleType != "car" && vehicleType != "bike" {
			writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{
				Code: "invalid_vehicle_type", Message: "vehicle_type must be car or bike",
			})
			return
		}

		keys, err := uniqueTrafficKeys(input.TraversalKeys)
		if err != nil {
			writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{
				Code: "invalid_traversal_keys", Message: err.Error(),
			})
			return
		}
		commands := make([][]string, len(keys))
		for index, traversalKey := range keys {
			commands[index] = []string{
				"GET", collection, location.EdgeObjectID(config.GraphVersion, traversalKey), "WITHFIELDS",
			}
		}

		responses, err := executeTrafficCommands(config.Store, commands)
		if err != nil {
			writeJSON(responseWriter, http.StatusBadGateway, ErrorResponse{
				Code: "tile38_query_failed", Message: err.Error(),
			})
			return
		}
		if len(responses) != len(keys) {
			writeJSON(responseWriter, http.StatusBadGateway, ErrorResponse{
				Code:    "tile38_response_invalid",
				Message: fmt.Sprintf("Tile38 returned %d responses for %d traversal keys", len(responses), len(keys)),
			})
			return
		}
		items := make([]TrafficItem, len(keys))
		for index, traversalKey := range keys {
			item, decodeErr := decodeTrafficItem(traversalKey, vehicleType, responses[index])
			if decodeErr != nil {
				writeJSON(responseWriter, http.StatusBadGateway, ErrorResponse{
					Code: "tile38_response_invalid", Message: decodeErr.Error(),
				})
				return
			}
			items[index] = item
		}
		writeJSON(responseWriter, http.StatusOK, TrafficQueryResponse{Items: items})
	}
}

func uniqueTrafficKeys(input []int64) ([]int64, error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("traversal_keys must contain at least one key")
	}
	if len(input) > maxTrafficQueryKeys {
		return nil, fmt.Errorf("traversal_keys must contain at most %d keys", maxTrafficQueryKeys)
	}
	seen := make(map[int64]struct{}, len(input))
	keys := make([]int64, 0, len(input))
	for _, key := range input {
		if key < 0 {
			return nil, fmt.Errorf("traversal_keys must not contain negative values")
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	return keys, nil
}

func executeTrafficCommands(store TileStore, commands [][]string) ([]string, error) {
	if batchStore, ok := store.(TileBatchStore); ok {
		return batchStore.DoBatch(commands)
	}
	responses := make([]string, len(commands))
	for index, command := range commands {
		response, err := store.Do(command...)
		if err != nil {
			return nil, err
		}
		responses[index] = response
	}
	return responses, nil
}

func decodeTrafficItem(traversalKey int64, vehicleType, response string) (TrafficItem, error) {
	item := TrafficItem{TraversalKey: traversalKey, VehicleType: vehicleType, TrafficStatus: "FREE"}
	var decoded struct {
		OK     bool           `json:"ok"`
		Fields map[string]any `json:"fields"`
	}
	if err := json.Unmarshal([]byte(response), &decoded); err != nil {
		return TrafficItem{}, fmt.Errorf("decode traffic fields for traversal_key=%d: %w", traversalKey, err)
	}
	if !decoded.OK || decoded.Fields == nil {
		return item, nil
	}

	fields := decoded.Fields
	prefix := vehicleType + "_"
	item.TrafficStatus = normalizedTrafficStatus(fields[prefix+"traffic_status"])
	item.RawTrafficStatus = optionalTrafficStatus(fields[prefix+"raw_traffic_status"])
	item.CurrentSpeed = floatField(fields, prefix+"current_speed")
	item.ReferenceSpeed = floatField(fields, prefix+"reference_speed")
	item.Ratio = floatField(fields, prefix+"ratio")
	item.Score = floatField(fields, prefix+"score")
	item.SampleCount = integerField(fields, prefix+"sample_count")
	item.DriverCount = integerField(fields, prefix+"driver_count")
	item.UpdatedAt = integerField(fields, prefix+"updated_at")
	item.StatusUpdatedAt = integerField(fields, prefix+"status_updated_at")
	item.LastSufficientAt = integerField(fields, prefix+"last_sufficient_at")
	item.FallbackStep = integerField(fields, prefix+"fallback_step")
	item.DataSufficient = booleanField(fields, prefix+"data_sufficient")
	item.MinimumDriverCount = integerField(fields, "minimum_driver_count")
	item.WindowSeconds = integerField(fields, "window_seconds")
	item.UpdateIntervalSeconds = integerField(fields, "update_interval_seconds")
	return item, nil
}

func optionalTrafficStatus(value any) string {
	status, _ := value.(string)
	status = strings.ToUpper(strings.TrimSpace(status))
	switch status {
	case "FREE", "MODERATE", "SLOW", "CONGESTED":
		return status
	default:
		return ""
	}
}

func booleanField(fields map[string]any, name string) *bool {
	value, ok := numberValue(fields[name])
	if !ok || (value != 0 && value != 1) {
		return nil
	}
	result := value == 1
	return &result
}

func normalizedTrafficStatus(value any) string {
	status, _ := value.(string)
	status = strings.ToUpper(strings.TrimSpace(status))
	switch status {
	case "FREE", "MODERATE", "SLOW", "CONGESTED":
		return status
	default:
		return "FREE"
	}
}

func floatField(fields map[string]any, name string) *float64 {
	value, ok := numberValue(fields[name])
	if !ok {
		return nil
	}
	return &value
}

func integerField(fields map[string]any, name string) *int64 {
	value, ok := numberValue(fields[name])
	if !ok || value != math.Trunc(value) || value < math.MinInt64 || value > math.MaxInt64 {
		return nil
	}
	result := int64(value)
	return &result
}

func numberValue(value any) (float64, bool) {
	number, ok := value.(float64)
	return number, ok && !math.IsNaN(number) && !math.IsInf(number, 0)
}
