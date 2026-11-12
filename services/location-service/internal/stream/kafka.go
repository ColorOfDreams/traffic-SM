// Package stream nối các bước xử lý GPS với Kafka:
// gps.raw -> trace builder -> gps.traces -> map matcher -> gps.matched -> traffic.
package stream

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Input là một message Kafka đã tách khỏi thư viện client để stage dễ test.
type Input struct {
	Topic     string
	Partition int32
	Offset    int64
	Key       []byte
	Value     []byte
}

// Message là một message cần ghi ra Kafka.
type Message struct {
	Topic string
	Key   []byte
	Value []byte
}

// Handler xử lý một message. Lỗi trả về chỉ được log; stage tự đẩy message hỏng
// sang dead-letter để không chặn partition.
type Handler func(ctx context.Context, input Input) error

// Publisher ghi message ra Kafka.
type Publisher interface {
	Publish(ctx context.Context, messages ...Message) error
}

// KafkaPublisher là Publisher dùng franz-go.
type KafkaPublisher struct {
	client *kgo.Client
}

func NewKafkaPublisher(brokers []string) (*KafkaPublisher, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.RecordPartitioner(kgo.UniformBytesPartitioner(64<<10, true, true, nil)),
		kgo.ProducerLinger(5*time.Millisecond),
	)
	if err != nil {
		return nil, fmt.Errorf("create Kafka producer: %w", err)
	}
	return &KafkaPublisher{client: client}, nil
}

func (publisher *KafkaPublisher) Publish(ctx context.Context, messages ...Message) error {
	if len(messages) == 0 {
		return nil
	}
	records := make([]*kgo.Record, len(messages))
	for index, message := range messages {
		records[index] = &kgo.Record{
			Topic: message.Topic,
			Key:   message.Key,
			Value: message.Value,
		}
	}
	return publisher.client.ProduceSync(ctx, records...).FirstErr()
}

func (publisher *KafkaPublisher) Close() {
	publisher.client.Close()
}

// ConsumerConfig mô tả một consumer group đọc một topic.
type ConsumerConfig struct {
	Brokers        []string
	Group          string
	Topic          string
	Workers        int           // số worker chạy song song, chia theo hash(key)
	CommitInterval time.Duration // chu kỳ commit offset đã xử lý xong
	MaxPollRecords int
}

func (config ConsumerConfig) validate() error {
	if len(config.Brokers) == 0 {
		return errors.New("Kafka brokers are required")
	}
	if config.Group == "" || config.Topic == "" {
		return errors.New("Kafka group and topic are required")
	}
	if config.Workers < 1 {
		return errors.New("consumer workers must be positive")
	}
	if config.MaxPollRecords < 1 {
		return errors.New("max poll records must be positive")
	}
	return nil
}

// RunConsumer đọc topic cho tới khi ctx bị hủy. Các record cùng key luôn đi vào
// cùng một worker nên thứ tự theo tài xế được giữ nguyên. Offset chỉ được đánh
// dấu commit sau khi cả batch xử lý xong (at-least-once).
func RunConsumer(ctx context.Context, config ConsumerConfig, handler Handler) error {
	if err := config.validate(); err != nil {
		return err
	}
	client, err := kgo.NewClient(
		kgo.SeedBrokers(config.Brokers...),
		kgo.ConsumerGroup(config.Group),
		kgo.ConsumeTopics(config.Topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.AutoCommitMarks(),
		kgo.AutoCommitInterval(config.CommitInterval),
		kgo.BlockRebalanceOnPoll(),
	)
	if err != nil {
		return fmt.Errorf("create Kafka consumer %s: %w", config.Group, err)
	}
	defer client.Close()

	logger := slog.With("group", config.Group, "topic", config.Topic)
	logger.Info("consumer started", "workers", config.Workers)

	for {
		fetches := client.PollRecords(ctx, config.MaxPollRecords)
		if fetches.IsClientClosed() || ctx.Err() != nil {
			return nil
		}
		for _, fetchError := range fetches.Errors() {
			logger.Error("fetch failed", "partition", fetchError.Partition, "error", fetchError.Err)
		}

		records := fetches.Records()
		if len(records) > 0 {
			processBatch(ctx, records, config.Workers, handler, logger)
			client.MarkCommitRecords(records...)
		}
		client.AllowRebalance()
	}
}

func processBatch(
	ctx context.Context,
	records []*kgo.Record,
	workers int,
	handler Handler,
	logger *slog.Logger,
) {
	shards := make([][]*kgo.Record, workers)
	for _, record := range records {
		shard := shardFor(record.Key, workers)
		shards[shard] = append(shards[shard], record)
	}

	var wait sync.WaitGroup
	for _, shard := range shards {
		if len(shard) == 0 {
			continue
		}
		wait.Add(1)
		go func(shard []*kgo.Record) {
			defer wait.Done()
			for _, record := range shard {
				input := Input{
					Topic:     record.Topic,
					Partition: record.Partition,
					Offset:    record.Offset,
					Key:       record.Key,
					Value:     record.Value,
				}
				if err := handler(ctx, input); err != nil {
					logger.Error(
						"handler failed",
						"partition", record.Partition,
						"offset", record.Offset,
						"error", err,
					)
				}
			}
		}(shard)
	}
	wait.Wait()
}

func shardFor(key []byte, workers int) int {
	if workers == 1 {
		return 0
	}
	hasher := fnv.New32a()
	_, _ = hasher.Write(key)
	return int(hasher.Sum32() % uint32(workers))
}
