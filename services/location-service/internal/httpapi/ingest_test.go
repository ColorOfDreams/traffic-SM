package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/stream"
)

type recordingPublisher struct {
	messages []stream.Message
	err      error
}

func (publisher *recordingPublisher) Publish(_ context.Context, messages ...stream.Message) error {
	if publisher.err != nil {
		return publisher.err
	}
	publisher.messages = append(publisher.messages, messages...)
	return nil
}

const validRecord = `{"driver_id":"7","t_timestamp":"00:01.0","lat":10.77,"lng":106.7,
"bearing":90,"bearing_acc":5,"horizontal_acc":4,"speed":8,"speed_acc":0.5,"time_delta":1,
"vertical_acc":3,"status":"IN TRIP","vehicle_type":"bike","time":"10/27/2026 8:00",
"timestamp":1793062801,"altitude":5}`

func postIngest(t *testing.T, publisher stream.Publisher, body string) *httptest.ResponseRecorder {
	t.Helper()
	handler, err := NewIngestHandler(publisher, "gps.raw")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/ingest", strings.NewReader(body))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestIngestPublishesValidRecordsAndReportsRejected(t *testing.T) {
	publisher := &recordingPublisher{}
	body := "[" + validRecord + `,{"driver_id":"8"}]`

	recorder := postIngest(t, publisher, body)

	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
	var response ingestResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Accepted != 1 || len(response.Rejected) != 1 || response.Rejected[0].Index != 1 {
		t.Fatalf("unexpected response: %+v", response)
	}
	if len(publisher.messages) != 1 || string(publisher.messages[0].Key) != "7" ||
		publisher.messages[0].Topic != "gps.raw" {
		t.Fatalf("unexpected messages: %+v", publisher.messages)
	}
}

func TestIngestAcceptsSingleObject(t *testing.T) {
	publisher := &recordingPublisher{}
	if recorder := postIngest(t, publisher, validRecord); recorder.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
	if len(publisher.messages) != 1 {
		t.Fatalf("got %d messages, want 1", len(publisher.messages))
	}
}

func TestIngestRejectsMalformedBody(t *testing.T) {
	publisher := &recordingPublisher{}
	for _, body := range []string{"", "not json", `{"unknown_field":1}`, "[1,2]"} {
		if recorder := postIngest(t, publisher, body); recorder.Code != http.StatusBadRequest {
			t.Fatalf("body %q: status = %d, want 400", body, recorder.Code)
		}
	}
	if len(publisher.messages) != 0 {
		t.Fatal("malformed bodies must not publish")
	}
}

func TestIngestReturns503WhenKafkaFails(t *testing.T) {
	publisher := &recordingPublisher{err: context.DeadlineExceeded}
	if recorder := postIngest(t, publisher, validRecord); recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
}
