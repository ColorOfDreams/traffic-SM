package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/stream"
)

const (
	maxIngestBodyBytes = 8 << 20
	maxIngestBatch     = 5000
)

// NewIngestHandler nhận một bản ghi GPS hoặc một mảng bản ghi, kiểm tra từng
// bản ghi rồi ghi vào Kafka. Trả 202 khi đã giao cho Kafka; bản ghi sai được
// liệt kê trong "rejected" và không chặn các bản ghi hợp lệ khác.
func NewIngestHandler(publisher stream.Publisher, topic string) (http.Handler, error) {
	if publisher == nil {
		return nil, fmt.Errorf("publisher is required")
	}
	if topic == "" {
		return nil, fmt.Errorf("topic is required")
	}
	return &ingestHandler{publisher: publisher, topic: topic}, nil
}

type ingestHandler struct {
	publisher stream.Publisher
	topic     string
}

type rejectedRecord struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}

type ingestResponse struct {
	Accepted int              `json:"accepted"`
	Rejected []rejectedRecord `json:"rejected"`
}

func (handler *ingestHandler) ServeHTTP(
	responseWriter http.ResponseWriter,
	request *http.Request,
) {
	request.Body = http.MaxBytesReader(responseWriter, request.Body, maxIngestBodyBytes)
	body, err := io.ReadAll(request.Body)
	if err != nil {
		writeJSON(responseWriter, http.StatusBadRequest, errorResponse{
			Error: fmt.Sprintf("read body: %v", err),
		})
		return
	}
	payloads, err := decodePayloads(body)
	if err != nil {
		writeJSON(responseWriter, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	if len(payloads) > maxIngestBatch {
		writeJSON(responseWriter, http.StatusRequestEntityTooLarge, errorResponse{
			Error: fmt.Sprintf("batch has %d records, limit is %d", len(payloads), maxIngestBatch),
		})
		return
	}

	response := ingestResponse{Rejected: []rejectedRecord{}}
	messages := make([]stream.Message, 0, len(payloads))
	for index, payload := range payloads {
		event, err := gps.Canonicalize(payload)
		if err != nil {
			response.Rejected = append(response.Rejected, rejectedRecord{Index: index, Error: err.Error()})
			continue
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			response.Rejected = append(response.Rejected, rejectedRecord{Index: index, Error: err.Error()})
			continue
		}
		messages = append(messages, stream.Message{
			Topic: handler.topic,
			Key:   []byte(event.DriverID),
			Value: encoded,
		})
	}

	if err := handler.publish(request.Context(), messages); err != nil {
		writeJSON(responseWriter, http.StatusServiceUnavailable, errorResponse{
			Error: fmt.Sprintf("publish to Kafka: %v", err),
		})
		return
	}
	response.Accepted = len(messages)
	writeJSON(responseWriter, http.StatusAccepted, response)
}

func (handler *ingestHandler) publish(ctx context.Context, messages []stream.Message) error {
	return handler.publisher.Publish(ctx, messages...)
}

// decodePayloads chấp nhận một object hoặc một mảng object.
func decodePayloads(body []byte) ([]gps.RequestPayload, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("request body is empty")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()

	if trimmed[0] == '[' {
		var payloads []gps.RequestPayload
		if err := decoder.Decode(&payloads); err != nil {
			return nil, fmt.Errorf("invalid JSON array: %v", err)
		}
		return payloads, nil
	}
	var payload gps.RequestPayload
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("invalid JSON body: %v", err)
	}
	return []gps.RequestPayload{payload}, nil
}
