package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/segmentio/kafka-go"
)

// Топики Kafka для событий Capabilities Service (п.13.1 ТЗ).
// Активных консьюмеров пока нет — будут использованы будущей Admin-панелью
// (capabilities уточнения ТЗ §2 п.4).
const (
	TopicVerifyStarted    = "capabilities.verify.started"
	TopicVerifyCompleted  = "capabilities.verify.completed"
	TopicVerifyFailed     = "capabilities.verify.failed"
	TopicAbuseDetected    = "capabilities.abuse.detected"
	TopicShadowBanApplied = "capabilities.shadowban.applied"
)

// Publisher — Kafka-реализация EventPublisher (п.13.1 ТЗ).
type Publisher struct {
	writer *kafka.Writer
}

func NewPublisher(brokers string) *Publisher {
	return &Publisher{
		writer: &kafka.Writer{
			Addr:         kafka.TCP(brokers),
			Balancer:     &kafka.LeastBytes{},
			WriteTimeout: 5 * time.Second,
		},
	}
}

func (p *Publisher) Close() error {
	return p.writer.Close()
}

// PublishVerifyStarted — capabilities.verify.started (п.13.1 ТЗ).
func (p *Publisher) PublishVerifyStarted(ctx context.Context, event domain.VerifyStartedEvent) error {
	return p.publish(ctx, TopicVerifyStarted, event)
}

// PublishVerifyCompleted — capabilities.verify.completed (п.13.1 ТЗ).
func (p *Publisher) PublishVerifyCompleted(ctx context.Context, event domain.VerifyCompletedEvent) error {
	return p.publish(ctx, TopicVerifyCompleted, event)
}

// PublishVerifyFailed — capabilities.verify.failed (п.13.1 ТЗ).
func (p *Publisher) PublishVerifyFailed(ctx context.Context, event domain.VerifyFailedEvent) error {
	return p.publish(ctx, TopicVerifyFailed, event)
}

// PublishAbuseDetected — capabilities.abuse.detected (п.13.1 ТЗ).
func (p *Publisher) PublishAbuseDetected(ctx context.Context, event domain.AbuseDetectedEvent) error {
	return p.publish(ctx, TopicAbuseDetected, event)
}

// PublishShadowBanApplied — capabilities.shadowban.applied (п.13.1 ТЗ).
func (p *Publisher) PublishShadowBanApplied(ctx context.Context, event domain.ShadowBanAppliedEvent) error {
	return p.publish(ctx, TopicShadowBanApplied, event)
}

func (p *Publisher) publish(ctx context.Context, topic string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("kafka publisher: marshal %s: %w", topic, err)
	}
	return p.writer.WriteMessages(ctx, kafka.Message{
		Topic: topic,
		Value: data,
	})
}

// ─── Mock publisher для локальной разработки ─────────────────────────────────

// MockPublisher — заглушка EventPublisher если KAFKA_BROKERS не задан.
type MockPublisher struct{}

func NewMockPublisher() *MockPublisher { return &MockPublisher{} }

func (m *MockPublisher) PublishVerifyStarted(_ context.Context, _ domain.VerifyStartedEvent) error {
	return nil
}
func (m *MockPublisher) PublishVerifyCompleted(_ context.Context, _ domain.VerifyCompletedEvent) error {
	return nil
}
func (m *MockPublisher) PublishVerifyFailed(_ context.Context, _ domain.VerifyFailedEvent) error {
	return nil
}
func (m *MockPublisher) PublishAbuseDetected(_ context.Context, _ domain.AbuseDetectedEvent) error {
	return nil
}
func (m *MockPublisher) PublishShadowBanApplied(_ context.Context, _ domain.ShadowBanAppliedEvent) error {
	return nil
}

