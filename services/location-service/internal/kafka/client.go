package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
	"github.com/twmb/franz-go/pkg/kgo"
)

type Client struct {
	client *kgo.Client
	topic  string
}

// Tạo client lưu trong ram cache trên docker
func NewClient(brokers []string, topic string) (*Client, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.DefaultProduceTopic(topic),
		kgo.RecordDeliveryTimeout(10*time.Second),
		// Mặc định franz-go là 10.000 record đang chờ gửi cùng lúc - đã xác nhận là bottleneck
		// thật ở benchmark 40.000 tài xế (kafka_pending_peak chạm đúng 10001, CSV processing
		// latency phình lên gần bằng RecordDeliveryTimeout vì Produce() bị chặn chờ chỗ trống).
		kgo.MaxBufferedRecords(50000),
	)
	if err != nil {
		return nil, fmt.Errorf("create Kafka client: %w", err)
	}
	return &Client{client: client, topic: topic}, nil
}

// Hàm lưu gps point với key là driverID,
func (client *Client) Produce(
	ctx context.Context,
	event location.CanonicalEvent,
	completed func(error),
) {
	// Enconde json
	value, err := json.Marshal(event)
	if err != nil {
		completed(fmt.Errorf("encode CanonicalEvent: %w", err))
		return
	}
	// Tạo kafka record với key = driverid
	client.client.Produce(ctx, &kgo.Record{
		Topic: client.topic,
		Key:   []byte(event.DriverID),
		Value: value,
	}, func(_ *kgo.Record, produceErr error) {
		completed(produceErr)
	})
}

// Đóng client, chờ xử li phàn cấn thiết trước khi giải phòng tài nguyên
func (client *Client) Close() {
	client.client.Close()
}
