package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"flash-sale-system/types"
	"github.com/segmentio/kafka-go"
)

type KafkaProducer struct {
	writer *kafka.Writer
}

// NewKafkaProducer creates a new Kafka producer
func NewKafkaProducer(brokers []string, topic string) *KafkaProducer {
	writer := &kafka.Writer{
		Addr:        kafka.TCP(brokers...),
		Topic:       topic,
		Compression: kafka.Snappy,
	}

	log.Printf("✅ Kafka producer initialized: brokers=%v, topic=%s", brokers, topic)
	return &KafkaProducer{writer: writer}
}

// SendMessage sends a message to Kafka
func (kp *KafkaProducer) SendMessage(ctx context.Context, msg types.KafkaMessage) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("failed to marshal message: %w", err)
	}

	err = kp.writer.WriteMessages(ctx, kafka.Message{
		Key:   []byte(fmt.Sprintf("user-%d", msg.UserID)),
		Value: data,
	})

	if err != nil {
		return fmt.Errorf("failed to write message: %w", err)
	}

	log.Printf("✅ Message sent to Kafka: OrderID=%s, UserID=%d", msg.Data, msg.UserID)
	return nil
}

// Close closes Kafka connection
func (kp *KafkaProducer) Close() error {
	return kp.writer.Close()
}

// KafkaConsumer for processing messages
type KafkaConsumer struct {
	reader *kafka.Reader
}

// NewKafkaConsumer creates a new Kafka consumer
func NewKafkaConsumer(brokers []string, topic string, groupID string) *KafkaConsumer {
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:  brokers,
		Topic:    topic,
		GroupID:  groupID,
		StartOffset: kafka.LastOffset,
	})

	log.Printf("✅ Kafka consumer initialized: topic=%s, group=%s", topic, groupID)
	return &KafkaConsumer{reader: reader}
}

// ReadMessages reads messages from Kafka
func (kc *KafkaConsumer) ReadMessages(ctx context.Context, handler func(types.KafkaMessage) error) error {
	for {
		msg, err := kc.reader.ReadMessage(ctx)
		if err != nil {
			return fmt.Errorf("failed to read message: %w", err)
		}

		var kafkaMsg types.KafkaMessage
		if err := json.Unmarshal(msg.Value, &kafkaMsg); err != nil {
			log.Printf("❌ Failed to unmarshal message: %v", err)
			continue
		}

		if err := handler(kafkaMsg); err != nil {
			log.Printf("❌ Error handling message: %v", err)
		}
	}
}

// Close closes Kafka connection
func (kc *KafkaConsumer) Close() error {
	return kc.reader.Close()
}
