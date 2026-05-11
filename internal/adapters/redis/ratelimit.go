package redis

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ikermy/capabilities-service/internal/config"
	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/ikermy/capabilities-service/internal/metrics"
	goredis "github.com/redis/go-redis/v9"
)

// RateLimiter — Redis-реализация rate limiting (п.7.3 ТЗ).
// Алгоритм: INCR + EXPIRE (sliding counter).
// Ключи: ratelimit:{type}:{identifier} — Приложение A ТЗ.
type RateLimiter struct {
	redis  *goredis.Client
	config config.RateLimitConfig
}

func NewRateLimiter(client *goredis.Client, cfg config.RateLimitConfig) *RateLimiter {
	return &RateLimiter{redis: client, config: cfg}
}

// Check проверяет все лимиты: IP (минута + час), user (минута + час), session, global (п.7.3 ТЗ).
// Возвращает AppError RATE_LIMIT_EXCEEDED если любой лимит превышен.
func (r *RateLimiter) Check(ctx context.Context, ip, userID, sessionID string) (*domain.LimitsInfo, error) {
	// 1. Проверяем IP (п.7.3 ТЗ: IP: 5 req/min, 20 req/hour).
	if err := r.checkLimit(ctx, "ip:"+ip, r.config.IPPerMinute, time.Minute); err != nil {
		return nil, err
	}
	if err := r.checkLimit(ctx, "ip_hour:"+ip, r.config.IPPerHour, time.Hour); err != nil {
		return nil, err
	}

	// 2. Проверяем userId если есть (п.7.3 ТЗ: user: 10 req/min, 50 req/hour).
	if userID != "" {
		if err := r.checkLimit(ctx, "user:"+userID, r.config.UserPerMinute, time.Minute); err != nil {
			return nil, err
		}
		if err := r.checkLimit(ctx, "user_hour:"+userID, r.config.UserPerHour, time.Hour); err != nil {
			return nil, err
		}
	}

	// 3. Проверяем session (п.7.3 ТЗ: sessionId: 5 req/min).
	if sessionID != "" {
		if err := r.checkLimit(ctx, "session:"+sessionID, r.config.SessionPerMin, time.Minute); err != nil {
			return nil, err
		}
	}

	// 4. Глобальный лимит (п.7.3 ТЗ: global: 100 req/min).
	if err := r.checkLimit(ctx, "global", r.config.GlobalPerMin, time.Minute); err != nil {
		return nil, err
	}

	// Вычисляем оставшиеся лимиты для ответа клиенту (п.10.1 ТЗ: limits.remaining).
	remaining := r.remainingForIP(ctx, ip)
	resetsAt := time.Now().Add(time.Minute).Truncate(time.Minute)

	return &domain.LimitsInfo{
		Remaining: remaining,
		ResetsAt:  resetsAt,
	}, nil
}

// IncrViolation фиксирует нарушение лимита для shadow ban триггера (п.8.2 ТЗ).
// При достижении порога 5 нарушений за час — вызывается ShadowBanManager.Ban.
func (r *RateLimiter) IncrViolation(ctx context.Context, identifier string) (int, error) {
	key := "violation:" + identifier
	count, err := r.redis.Incr(ctx, key).Result()
	if err != nil {
		return 0, err
	}
	if count == 1 {
		r.redis.Expire(ctx, key, time.Hour)
	}
	return int(count), nil
}

// checkLimit — базовая проверка одного счётчика через Redis INCR+EXPIRE.
func (r *RateLimiter) checkLimit(ctx context.Context, key string, limit int, window time.Duration) error {
	current, err := r.redis.Incr(ctx, "ratelimit:"+key).Result()
	if err != nil {
		// При ошибке Redis — пропускаем (fail open), не блокируем пользователей.
		return nil
	}
	if current == 1 {
		r.redis.Expire(ctx, "ratelimit:"+key, window)
	}
	if int(current) > limit {
		// Определяем тип лимита из ключа для метрики (п.15.1 ТЗ).
		limitType := "global"
		switch {
		case len(key) > 3 && key[:3] == "ip:":
			limitType = "ip"
		case len(key) > 5 && key[:5] == "user:":
			limitType = "user"
		case len(key) > 8 && key[:8] == "session:":
			limitType = "session"
		case len(key) > 8 && key[:8] == "ip_hour:":
			limitType = "ip"
		case len(key) > 10 && key[:10] == "user_hour:":
			limitType = "user"
		}
		metrics.RateLimitHits.WithLabelValues(limitType).Inc()
		return domain.NewRateLimitExceededError(
			time.Now().Add(window).Format(time.RFC3339),
			max(0, limit-int(current)),
		)
	}
	return nil
}

// remainingForIP возвращает оставшиеся запросы для IP в текущей минуте.
func (r *RateLimiter) remainingForIP(ctx context.Context, ip string) int {
	val, err := r.redis.Get(ctx, "ratelimit:ip:"+ip).Int()
	if err != nil {
		return r.config.IPPerMinute
	}
	return max(0, r.config.IPPerMinute-val)
}

// ─── In-Memory mock для локальной разработки ──────────────────────────────────

// MemoryRateLimiter — заглушка RateLimiter для dev без Redis.
type MemoryRateLimiter struct{}

func NewMemoryRateLimiter() *MemoryRateLimiter { return &MemoryRateLimiter{} }

func (m *MemoryRateLimiter) Check(_ context.Context, _, _, _ string) (*domain.LimitsInfo, error) {
	return &domain.LimitsInfo{Remaining: 5, ResetsAt: time.Now().Add(time.Minute)}, nil
}

func (m *MemoryRateLimiter) IncrViolation(_ context.Context, _ string) (int, error) {
	return 0, nil
}

// ─── RevisionCache — кэш ревизий в Redis ─────────────────────────────────────

const revisionsCacheKey = "revisions:list"
const revisionsCacheTTL = 24 * time.Hour

// RevisionCache — Redis-кэш для ревизий (п.6.3 ТЗ, Приложение A ТЗ).
// TTL: 24 часа. Используется как fallback если BFF недоступен при старте.
type RevisionCache struct {
	redis *goredis.Client
}

func NewRevisionCache(client *goredis.Client) *RevisionCache {
	return &RevisionCache{redis: client}
}

func (c *RevisionCache) Save(ctx context.Context, revisions []domain.RevisionConfig) error {
	data, err := json.Marshal(revisions)
	if err != nil {
		return fmt.Errorf("revision cache: marshal: %w", err)
	}
	return c.redis.Set(ctx, revisionsCacheKey, data, revisionsCacheTTL).Err()
}

func (c *RevisionCache) Load(ctx context.Context) ([]domain.RevisionConfig, error) {
	data, err := c.redis.Get(ctx, revisionsCacheKey).Bytes()
	if err != nil {
		return nil, fmt.Errorf("revision cache: get: %w", err)
	}
	var revisions []domain.RevisionConfig
	if err := json.Unmarshal(data, &revisions); err != nil {
		return nil, fmt.Errorf("revision cache: unmarshal: %w", err)
	}
	return revisions, nil
}



