package stream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/matching"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/trace"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/traffic"
)

// Topics gom tên các topic của pipeline.
type Topics struct {
	Raw        string
	Traces     string
	Matched    string
	DeadLetter string
}

// deadLetterEnvelope giữ nguyên message gốc cùng lý do thất bại để có thể replay.
type deadLetterEnvelope struct {
	Stage     string          `json:"stage"`
	Error     string          `json:"error"`
	Topic     string          `json:"topic"`
	Partition int32           `json:"partition"`
	Offset    int64           `json:"offset"`
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value,omitempty"`
	RawValue  []byte          `json:"raw_value,omitempty"`
	FailedAt  time.Time       `json:"failed_at"`
}

// DeadLetter đẩy message không xử lý được sang topic dead-letter.
type DeadLetter struct {
	publisher Publisher
	topic     string
	now       func() time.Time
}

func NewDeadLetter(publisher Publisher, topic string) *DeadLetter {
	return &DeadLetter{publisher: publisher, topic: topic, now: time.Now}
}

func (deadLetter *DeadLetter) Send(
	ctx context.Context,
	stage string,
	input Input,
	cause error,
) error {
	envelope := deadLetterEnvelope{
		Stage:     stage,
		Error:     cause.Error(),
		Topic:     input.Topic,
		Partition: input.Partition,
		Offset:    input.Offset,
		Key:       string(input.Key),
		FailedAt:  deadLetter.now().UTC(),
	}
	if json.Valid(input.Value) {
		envelope.Value = input.Value
	} else {
		envelope.RawValue = input.Value
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("encode dead letter: %w", err)
	}
	slog.Warn("dead letter", "stage", stage, "topic", input.Topic, "offset", input.Offset, "error", cause)
	return deadLetter.publisher.Publish(ctx, Message{
		Topic: deadLetter.topic,
		Key:   input.Key,
		Value: encoded,
	})
}

// TraceBuilder: gps.raw -> gps.traces.
type TraceBuilder struct {
	buffer     *trace.Buffer
	publisher  Publisher
	deadLetter *DeadLetter
	traceTopic string
}

func NewTraceBuilder(
	buffer *trace.Buffer,
	publisher Publisher,
	deadLetter *DeadLetter,
	traceTopic string,
) (*TraceBuilder, error) {
	if buffer == nil || publisher == nil || deadLetter == nil || traceTopic == "" {
		return nil, errors.New("trace builder requires buffer, publisher, dead letter and topic")
	}
	return &TraceBuilder{
		buffer:     buffer,
		publisher:  publisher,
		deadLetter: deadLetter,
		traceTopic: traceTopic,
	}, nil
}

func (builder *TraceBuilder) Handle(ctx context.Context, input Input) error {
	var payload gps.RequestPayload
	decoder := json.NewDecoder(bytes.NewReader(input.Value))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		return builder.deadLetter.Send(ctx, "trace-builder", input, fmt.Errorf("invalid JSON: %w", err))
	}
	event, err := gps.Canonicalize(payload)
	if err != nil {
		return builder.deadLetter.Send(ctx, "trace-builder", input, fmt.Errorf("invalid event: %w", err))
	}
	emitted, err := builder.buffer.Add(event)
	if err != nil {
		// Thường là điểm cũ hơn điểm trước (Kafka giao lại hoặc dữ liệu lệch giờ).
		return builder.deadLetter.Send(ctx, "trace-builder", input, fmt.Errorf("rejected by buffer: %w", err))
	}
	if emitted == nil {
		return nil
	}
	encoded, err := json.Marshal(emitted)
	if err != nil {
		return fmt.Errorf("encode trace: %w", err)
	}
	return builder.publisher.Publish(ctx, Message{
		Topic: builder.traceTopic,
		Key:   []byte(emitted.DriverID),
		Value: encoded,
	})
}

// Matcher: gps.traces -> gps.matched.
type Matcher struct {
	strategy       matching.Strategy
	publisher      Publisher
	deadLetter     *DeadLetter
	matchedTopic   string
	maxAttempts    int
	retryBackoff   time.Duration
	sleep          func(context.Context, time.Duration) error
}

func NewMatcher(
	strategy matching.Strategy,
	publisher Publisher,
	deadLetter *DeadLetter,
	matchedTopic string,
	maxAttempts int,
) (*Matcher, error) {
	if strategy == nil || publisher == nil || deadLetter == nil || matchedTopic == "" {
		return nil, errors.New("matcher requires strategy, publisher, dead letter and topic")
	}
	if maxAttempts < 1 {
		return nil, errors.New("max attempts must be positive")
	}
	return &Matcher{
		strategy:     strategy,
		publisher:    publisher,
		deadLetter:   deadLetter,
		matchedTopic: matchedTopic,
		maxAttempts:  maxAttempts,
		retryBackoff: 200 * time.Millisecond,
		sleep:        sleepContext,
	}, nil
}

func (matcher *Matcher) Handle(ctx context.Context, input Input) error {
	var current trace.Trace
	if err := json.Unmarshal(input.Value, &current); err != nil {
		return matcher.deadLetter.Send(ctx, "matcher", input, fmt.Errorf("invalid trace JSON: %w", err))
	}

	var observations []matching.MatchedObservation
	var matchErr error
	for attempt := 1; attempt <= matcher.maxAttempts; attempt++ {
		observations, matchErr = matcher.strategy.Match(ctx, current)
		if matchErr == nil {
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt < matcher.maxAttempts {
			if err := matcher.sleep(ctx, matcher.retryBackoff*time.Duration(attempt)); err != nil {
				return err
			}
		}
	}
	if matchErr != nil {
		return matcher.deadLetter.Send(ctx, "matcher", input, fmt.Errorf(
			"match failed after %d attempts: %w", matcher.maxAttempts, matchErr,
		))
	}

	observations = matching.FreshObservations(current, observations)
	messages := make([]Message, 0, len(observations))
	for _, observation := range observations {
		encoded, err := json.Marshal(observation)
		if err != nil {
			return fmt.Errorf("encode matched observation: %w", err)
		}
		messages = append(messages, Message{
			Topic: matcher.matchedTopic,
			Key:   []byte(observation.DriverID),
			Value: encoded,
		})
	}
	return matcher.publisher.Publish(ctx, messages...)
}

// Traffic: gps.matched -> cửa sổ tốc độ -> trạng thái tắc nghẽn.
type Traffic struct {
	processor  *traffic.Processor
	store      *StateStore
	deadLetter *DeadLetter
	now        func() time.Time
}

func NewTraffic(
	processor *traffic.Processor,
	store *StateStore,
	deadLetter *DeadLetter,
) (*Traffic, error) {
	if processor == nil || store == nil || deadLetter == nil {
		return nil, errors.New("traffic stage requires processor, store and dead letter")
	}
	return &Traffic{
		processor:  processor,
		store:      store,
		deadLetter: deadLetter,
		now:        time.Now,
	}, nil
}

func (stage *Traffic) Handle(ctx context.Context, input Input) error {
	var observation matching.MatchedObservation
	if err := json.Unmarshal(input.Value, &observation); err != nil {
		return stage.deadLetter.Send(ctx, "traffic", input, fmt.Errorf("invalid observation JSON: %w", err))
	}
	if err := stage.processor.Add(observation, stage.now().UTC()); err != nil {
		return stage.deadLetter.Send(ctx, "traffic", input, fmt.Errorf("rejected by processor: %w", err))
	}
	return nil
}

// Flush đóng các cửa sổ đã hết hạn và lưu trạng thái tắc nghẽn mới nhất.
func (stage *Traffic) Flush(ctx context.Context) error {
	states, err := stage.processor.Flush(ctx, stage.now().UTC())
	stage.store.Update(states...)
	return err
}

// RunFlusher gọi Flush theo chu kỳ cho tới khi ctx bị hủy.
func (stage *Traffic) RunFlusher(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := stage.Flush(ctx); err != nil {
				slog.Error("flush traffic windows", "error", err)
			}
		}
	}
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
