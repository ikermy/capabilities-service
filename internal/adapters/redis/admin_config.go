package redis

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ikermy/capabilities-service/internal/domain"
	goredis "github.com/redis/go-redis/v9"
)

const (
	keyRateLimitConfig = "config:ratelimit"
	keyServiceConfig   = "config:service"
)

// AdminConfigStore — Redis-реализация хранилища runtime-конфигурации (п.11.2 ТЗ).
// Позволяет менять rate limits и настройки сервиса без перезапуска.
type AdminConfigStore struct {
	redis *goredis.Client
}

func NewAdminConfigStore(client *goredis.Client) *AdminConfigStore {
	return &AdminConfigStore{redis: client}
}

// GetRateLimitConfig — получить текущий rate limit конфиг из Redis.
func (s *AdminConfigStore) GetRateLimitConfig(ctx context.Context) (domain.RateLimitAdminConfig, error) {
	data, err := s.redis.Get(ctx, keyRateLimitConfig).Bytes()
	if err == goredis.Nil {
		// Возвращаем дефолтные значения если ключ не установлен.
		return domain.RateLimitAdminConfig{
			IPPerMinute:   5,
			IPPerHour:     20,
			UserPerMinute: 10,
			UserPerHour:   50,
		}, nil
	}
	if err != nil {
		return domain.RateLimitAdminConfig{}, fmt.Errorf("admin config: get rate limit: %w", err)
	}
	var cfg domain.RateLimitAdminConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return domain.RateLimitAdminConfig{}, fmt.Errorf("admin config: unmarshal rate limit: %w", err)
	}
	return cfg, nil
}

// SetRateLimitConfig — сохранить rate limit конфиг в Redis.
func (s *AdminConfigStore) SetRateLimitConfig(ctx context.Context, cfg domain.RateLimitAdminConfig) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("admin config: marshal rate limit: %w", err)
	}
	if err := s.redis.Set(ctx, keyRateLimitConfig, data, 0).Err(); err != nil {
		return fmt.Errorf("admin config: set rate limit: %w", err)
	}
	return nil
}

// GetServiceConfig — получить текущий service конфиг из Redis.
func (s *AdminConfigStore) GetServiceConfig(ctx context.Context) (domain.ServiceAdminConfig, error) {
	data, err := s.redis.Get(ctx, keyServiceConfig).Bytes()
	if err == goredis.Nil {
		return domain.ServiceAdminConfig{Enabled: true}, nil
	}
	if err != nil {
		return domain.ServiceAdminConfig{}, fmt.Errorf("admin config: get service config: %w", err)
	}
	var cfg domain.ServiceAdminConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return domain.ServiceAdminConfig{}, fmt.Errorf("admin config: unmarshal service config: %w", err)
	}
	return cfg, nil
}

// SetServiceConfig — сохранить service конфиг в Redis.
func (s *AdminConfigStore) SetServiceConfig(ctx context.Context, cfg domain.ServiceAdminConfig) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("admin config: marshal service config: %w", err)
	}
	if err := s.redis.Set(ctx, keyServiceConfig, data, 0).Err(); err != nil {
		return fmt.Errorf("admin config: set service config: %w", err)
	}
	return nil
}

