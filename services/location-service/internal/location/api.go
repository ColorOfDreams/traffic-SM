package location

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

const maxCSVBodyBytes = 10 << 20

type EventProducer interface {
	Produce(
		ctx context.Context,
		event CanonicalEvent,
		completed func(error),
	)
}

type locationsResponse struct {
	Received                   int          `json:"received"`
	Published                  int          `json:"published"`
	Rejected                   int          `json:"rejected"`
	Filtered                   int          `json:"filtered"`
	FilteredHorizontalAccuracy int          `json:"filtered_horizontal_accuracy"`
	PublishFailed              int          `json:"publish_failed"`
	Error                      *errorDetail `json:"error,omitempty"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Row     int    `json:"row,omitempty"`
}

type publishTracker struct {
	waitGroup sync.WaitGroup
	published atomic.Int64
	failed    atomic.Int64
	pending   atomic.Int64
	peak      atomic.Int64
}

func (tracker *publishTracker) start() {
	tracker.waitGroup.Add(1)
	pending := tracker.pending.Add(1)
	for {
		peak := tracker.peak.Load()
		if pending <= peak || tracker.peak.CompareAndSwap(peak, pending) {
			return
		}
	}
}

func (tracker *publishTracker) complete(err error) {
	if err != nil {
		tracker.failed.Add(1)
	} else {
		tracker.published.Add(1)
	}
	tracker.pending.Add(-1)
	tracker.waitGroup.Done()
}

func NewHandler(
	producer EventProducer,
	metrics *PerformanceMetrics,
) *http.ServeMux {
	// mux
	mux := http.NewServeMux()
	// Truy cập endpoint gọi đến hàm health
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("GET /metrics/performance", func(
		responseWriter http.ResponseWriter,
		_ *http.Request,
	) {
		writeJSON(responseWriter, http.StatusOK, metrics.Snapshot())
	})
	mux.HandleFunc("GET /metrics", func(
		responseWriter http.ResponseWriter,
		_ *http.Request,
	) {
		writePrometheusMetrics(responseWriter, metrics.Snapshot())
	})

	// Khi nhận được post từ location giả định, gọi hàm receiveLocation
	mux.HandleFunc("POST /locations", func(
		responseWriter http.ResponseWriter,
		request *http.Request,
	) {
		receiveLocations(responseWriter, request, producer, metrics)
	})
	return mux
}

// Hàm check health
func health(responseWriter http.ResponseWriter, _ *http.Request) {
	writeJSON(responseWriter, http.StatusOK, map[string]string{"status": "ok"})
}

// Hàm
func receiveLocations(
	responseWriter http.ResponseWriter,
	request *http.Request,
	producer EventProducer,
	metrics *PerformanceMetrics,
) {
	startedAt := time.Now()
	request.Body = http.MaxBytesReader(
		responseWriter,
		request.Body,
		maxCSVBodyBytes,
	)

	tracker := &publishTracker{}
	csvStartedAt := time.Now()
	// Gọi hàm đọc tuần tự CSV, gửi cho kafka
	stats, inputError := ProcessCSV(
		request.Body,
		func(event CanonicalEvent) {
			tracker.start()
			// GHi vào trong gps.raw trong kafka
			producer.Produce(
				request.Context(),
				event,
				tracker.complete,
			)
		},
	)
	csvProcessingDuration := time.Since(csvStartedAt)
	deliveryWaitStartedAt := time.Now()
	tracker.waitGroup.Wait()
	deliveryWaitDuration := time.Since(deliveryWaitStartedAt)
	// Response  trả ra số receved thành công và thất bại
	response := locationsResponse{
		Received:                   stats.Received,
		Published:                  int(tracker.published.Load()),
		Rejected:                   stats.Rejected,
		Filtered:                   stats.Filtered,
		FilteredHorizontalAccuracy: stats.FilteredHorizontalAccuracy,
		PublishFailed:              int(tracker.failed.Load()),
	}
	metrics.observeAPI(
		apiTimings{
			Total: time.Since(startedAt), CSVProcessing: csvProcessingDuration,
			KafkaDeliveryWait: deliveryWaitDuration, KafkaPendingPeak: tracker.peak.Load(),
		},
		response.Received,
		response.Published,
		response.Rejected,
		response.Filtered,
		response.FilteredHorizontalAccuracy,
		response.PublishFailed,
	)

	if inputError != nil {
		response.Error = &errorDetail{
			Code:    inputError.Code,
			Message: inputError.Message,
			Row:     inputError.Row,
		}
		writeJSON(responseWriter, http.StatusBadRequest, response)
		return
	}
	// Nếu là event ok mà ko gửi được cho kafka báo lỗi
	if response.PublishFailed > 0 {
		response.Error = &errorDetail{
			Code:    "kafka_publish_failed",
			Message: "one or more CanonicalEvents could not be stored in Kafka",
		}
		writeJSON(responseWriter, http.StatusServiceUnavailable, response)
		return
	}
	if response.Published == 0 && response.Rejected > 0 {
		response.Error = &errorDetail{
			Code:    "all_records_rejected",
			Message: "all GPS records failed validation",
		}
		writeJSON(responseWriter, http.StatusUnprocessableEntity, response)
		return
	}

	writeJSON(responseWriter, http.StatusAccepted, response)
}

func writeJSON(responseWriter http.ResponseWriter, status int, value any) {
	responseWriter.Header().Set("Content-Type", "application/json; charset=utf-8")
	responseWriter.WriteHeader(status)
	_ = json.NewEncoder(responseWriter).Encode(value)
}
