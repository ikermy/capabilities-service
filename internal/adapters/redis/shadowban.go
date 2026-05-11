package redis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/ikermy/capabilities-service/internal/metrics"
	goredis "github.com/redis/go-redis/v9"
)

// HashChecker — Redis-реализация проверки повторных изображений (п.7.4 ТЗ).
// Ключ: hash:{userId}:{sha256(imageData)} — Приложение A ТЗ.
// TTL: HASH_CHECK_TTL (default 1h).
type HashChecker struct {
	redis *goredis.Client
	ttl   time.Duration
}

func NewHashChecker(client *goredis.Client, ttl time.Duration) *HashChecker {
	return &HashChecker{redis: client, ttl: ttl}
}

// Check проверяет, обрабатывали ли мы это изображение недавно (п.7.4 ТЗ).
// Если уже обрабатывалось — возвращает AppError ALREADY_PROCESSED.
// Счётчик повторений нужен для shadow ban триггера (п.8.2 ТЗ: 10 повторов → бан).
func (h *HashChecker) Check(ctx context.Context, imageData []byte, userID string) error {
	key := h.buildKey(imageData, userID)

	// Проверяем наличие и инкрементируем счётчик атомарно.
	count, err := h.redis.Incr(ctx, key).Result()
	if err != nil {
		// Fail open — при ошибке Redis не блокируем пользователя.
		return nil
	}

	// При первом появлении — устанавливаем TTL.
	if count == 1 {
		h.redis.Expire(ctx, key, h.ttl)
		return nil
	}

	// Повторная загрузка — фиксируем метрику и возвращаем ошибку.
	metrics.HashDuplicates.Inc()
	return domain.NewAlreadyProcessedError()
}

// GetRepeatCount возвращает количество повторных загрузок одного hash (п.8.2 ТЗ).
// Используется для принятия решения о shadow ban: count >= 10 → бан.
func (h *HashChecker) GetRepeatCount(ctx context.Context, imageData []byte, userID string) (int, error) {
	key := h.buildKey(imageData, userID)
	count, err := h.redis.Get(ctx, key).Int()
	if errors.Is(err, goredis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("hash checker: get count: %w", err)
	}
	return count, nil
}

// buildKey формирует ключ: hash:{userId}:{sha256(imageData)} — Приложение A ТЗ.
func (h *HashChecker) buildKey(imageData []byte, userID string) string {
	sum := sha256.Sum256(imageData)
	hashStr := hex.EncodeToString(sum[:])
	return fmt.Sprintf("hash:%s:%s", userID, hashStr)
}

// ─── In-Memory mock ──────────────────────────────────────────────────────────

type MemoryHashChecker struct{}

func NewMemoryHashChecker() *MemoryHashChecker { return &MemoryHashChecker{} }

func (m *MemoryHashChecker) Check(_ context.Context, _ []byte, _ string) error { return nil }

func (m *MemoryHashChecker) GetRepeatCount(_ context.Context, _ []byte, _ string) (int, error) {
	return 0, nil
}

// ─── ShadowBanManager ────────────────────────────────────────────────────────

// ShadowBanManager — Redis-реализация shadow ban (п.8 ТЗ).
// Ключ: shadowban:{identifier} — Приложение A ТЗ.
// Нечёткое время бана — jitter предотвращает вычисление момента снятия бана (п.8.3 ТЗ).
type ShadowBanManager struct {
	redis     *goredis.Client
	durations shadowBanDurations
}

type shadowBanDurations struct {
	RateLimitBase     time.Duration
	RateLimitJitter   time.Duration
	HashAbuseBase     time.Duration
	HashAbuseJitter   time.Duration
	AutoPatternBase   time.Duration
	AutoPatternJitter time.Duration
}

func NewShadowBanManager(client *goredis.Client,
	rateLimitBase, rateLimitJitter,
	hashAbuseBase, hashAbuseJitter,
	autoPatternBase, autoPatternJitter time.Duration,
) *ShadowBanManager {
	return &ShadowBanManager{
		redis: client,
		durations: shadowBanDurations{
			RateLimitBase:     rateLimitBase,
			RateLimitJitter:   rateLimitJitter,
			HashAbuseBase:     hashAbuseBase,
			HashAbuseJitter:   hashAbuseJitter,
			AutoPatternBase:   autoPatternBase,
			AutoPatternJitter: autoPatternJitter,
		},
	}
}

// Ban добавляет пользователя в shadow ban с нечётким временем (п.8.3 ТЗ).
// Нечёткость: actualDuration = Base ± random(Jitter).
// Злоумышленник не может вычислить когда бан снимется.
func (s *ShadowBanManager) Ban(ctx context.Context, identifier, reason string) error {
	base, jitter := s.durationForReason(reason)
	actualDuration := base + randomJitter(jitter)
	return s.banFor(ctx, identifier, reason, actualDuration)
}

// BanWithDuration добавляет пользователя в shadow ban с явной продолжительностью (Admin API п.11.2 ТЗ).
func (s *ShadowBanManager) BanWithDuration(ctx context.Context, identifier, reason string, duration time.Duration) error {
	return s.banFor(ctx, identifier, reason, duration)
}

func (s *ShadowBanManager) banFor(ctx context.Context, identifier, reason string, duration time.Duration) error {
	banInfo := domain.ShadowBanInfo{
		Reason:    reason,
		BannedAt:  time.Now(),
		ExpiresAt: time.Now().Add(duration),
	}
	data, err := json.Marshal(banInfo)
	if err != nil {
		return fmt.Errorf("shadow ban: marshal: %w", err)
	}
	if err := s.redis.Set(ctx, "shadowban:"+identifier, data, duration).Err(); err != nil {
		return err
	}
	metrics.ShadowBansActive.Inc()
	return nil
}

// IsBanned проверяет, забанен ли пользователь по любому из идентификаторов (п.8 ТЗ).
// Идентификаторы: "ip:{ip}", "user:{userId}", "session:{sessionId}".
func (s *ShadowBanManager) IsBanned(ctx context.Context, identifiers []string) (*domain.ShadowBanInfo, bool) {
	for _, id := range identifiers {
		data, err := s.redis.Get(ctx, "shadowban:"+id).Bytes()
		if errors.Is(err, goredis.Nil) {
			continue
		}
		if err != nil {
			continue
		}
		var info domain.ShadowBanInfo
		if err := json.Unmarshal(data, &info); err != nil {
			continue
		}
		return &info, true
	}
	return nil, false
}

// Unban снимает shadow ban (Admin API DELETE /admin/shadow-bans/:id, п.11.2 ТЗ).
func (s *ShadowBanManager) Unban(ctx context.Context, identifier string) error {
	if err := s.redis.Del(ctx, "shadowban:"+identifier).Err(); err != nil {
		return err
	}
	metrics.ShadowBansActive.Dec()
	return nil
}

// ListActive возвращает список активных банов (Admin API GET /admin/shadow-bans, п.11.2 ТЗ).
// Использует SCAN для перечисления ключей — не блокирует Redis.
// Возвращает domain.ShadowBanEntry с заполненным Identifier.
func (s *ShadowBanManager) ListActive(ctx context.Context) ([]domain.ShadowBanEntry, error) {
	var cursor uint64
	var result []domain.ShadowBanEntry
	for {
		keys, nextCursor, err := s.redis.Scan(ctx, cursor, "shadowban:*", 100).Result()
		if err != nil {
			return nil, fmt.Errorf("shadow ban: scan: %w", err)
		}
		for _, key := range keys {
			identifier := strings.TrimPrefix(key, "shadowban:")
			data, err := s.redis.Get(ctx, key).Bytes()
			if err != nil {
				continue
			}
			var info domain.ShadowBanInfo
			if err := json.Unmarshal(data, &info); err != nil {
				continue
			}
			result = append(result, domain.ShadowBanEntry{
				Identifier: identifier,
				Reason:     info.Reason,
				BannedAt:   info.BannedAt.Format("2006-01-02T15:04:05Z"),
				ExpiresAt:  info.ExpiresAt.Format("2006-01-02T15:04:05Z"),
			})
		}
		cursor = nextCursor
		if cursor == 0 {
			break
		}
	}
	return result, nil
}

func (s *ShadowBanManager) durationForReason(reason string) (base, jitter time.Duration) {
	switch reason {
	case domain.ShadowBanReasonHashAbuse:
		return s.durations.HashAbuseBase, s.durations.HashAbuseJitter
	case domain.ShadowBanReasonAutoPattern:
		return s.durations.AutoPatternBase, s.durations.AutoPatternJitter
	default: // rate_limit + manual
		return s.durations.RateLimitBase, s.durations.RateLimitJitter
	}
}

// randomJitter генерирует случайное смещение в диапазоне [-jitter, +jitter] (п.8.3 ТЗ).
// math/rand достаточен — это не security-критично, нужна лишь непредсказуемость для атакующего.
func randomJitter(jitter time.Duration) time.Duration {
	if jitter == 0 {
		return 0
	}
	// Используем math/rand вместо time.Now().UnixNano() — иначе при быстрых вызовах
	// UnixNano меняется незначительно и jitter получается одинаковым (п.8.3 ТЗ).
	pseudo := rand.Int63n(int64(jitter * 2))
	return time.Duration(pseudo) - jitter
}

// ─── In-Memory mock ShadowBanManager ─────────────────────────────────────────

type MemoryShadowBanManager struct{}

func NewMemoryShadowBanManager() *MemoryShadowBanManager { return &MemoryShadowBanManager{} }

func (m *MemoryShadowBanManager) IsBanned(_ context.Context, _ []string) (*domain.ShadowBanInfo, bool) {
	return nil, false
}
func (m *MemoryShadowBanManager) Ban(_ context.Context, _, _ string) error { return nil }
func (m *MemoryShadowBanManager) BanWithDuration(_ context.Context, _, _ string, _ time.Duration) error {
	return nil
}
func (m *MemoryShadowBanManager) Unban(_ context.Context, _ string) error { return nil }
func (m *MemoryShadowBanManager) ListActive(_ context.Context) ([]domain.ShadowBanEntry, error) {
	return nil, nil
}
