package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
)

// Sender gửi các lô sự kiện tới cổng ingest (POST mảng JSON).
type Sender struct {
	url       string
	client    *http.Client
	batchSize int
	workers   int
	stats     *Stats
}

func NewSender(url string, batchSize, workers int, stats *Stats) *Sender {
	return &Sender{
		url:       url,
		client:    &http.Client{Timeout: 10 * time.Second},
		batchSize: max(batchSize, 1),
		workers:   max(workers, 1),
		stats:     stats,
	}
}

// Run đọc từ in cho tới khi ctx bị hủy hoặc in được đóng.
func (sender *Sender) Run(ctx context.Context, in <-chan []gps.RequestPayload) {
	var wait sync.WaitGroup
	for range sender.workers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case events, open := <-in:
					if !open {
						return
					}
					for start := 0; start < len(events); start += sender.batchSize {
						end := min(start+sender.batchSize, len(events))
						sender.post(ctx, events[start:end])
					}
				}
			}
		}()
	}
	wait.Wait()
}

func (sender *Sender) post(ctx context.Context, events []gps.RequestPayload) {
	body, err := json.Marshal(events)
	if err != nil {
		sender.stats.SendFailures.Add(int64(len(events)))
		return
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, sender.url, bytes.NewReader(body))
	if err != nil {
		sender.stats.SendFailures.Add(int64(len(events)))
		return
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := sender.client.Do(request)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("ingest request failed", "error", err)
		}
		sender.stats.SendFailures.Add(int64(len(events)))
		return
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	if response.StatusCode != http.StatusAccepted {
		slog.Warn("ingest rejected batch", "status", response.StatusCode)
		sender.stats.SendFailures.Add(int64(len(events)))
		return
	}
	sender.stats.Sent.Add(int64(len(events)))
}
