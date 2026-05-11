package redis

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/ikermy/capabilities-service/internal/config"
	goredis "github.com/redis/go-redis/v9"
)

// newTestRedis запускает встроенный miniredis и возвращает клиент + функцию закрытия.
func newTestRedis(t *testing.T) (*goredis.Client, *miniredis.Miniredis) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis.Run: %v", err)
	}
	client := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = client.Close()
		mr.Close()
	})
	return client, mr
}

// ─── RateLimiter Tests ────────────────────────────────────────────────────────

func TestRateLimiter_CheckIP_FirstFivePass(t *testing.T) {
	// п.16.1 ТЗ: первые 5 запросов проходят
	rdb, _ := newTestRedis(t)
	cfg := config.RateLimitConfig{
		IPPerMinute:   5,
		IPPerHour:     20,
		UserPerMinute: 10,
		UserPerHour:   50,
		SessionPerMin: 5,
		GlobalPerMin:  100,
	}
	limiter := NewRateLimiter(rdb, cfg)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		_, err := limiter.Check(ctx, "192.168.1.1", "", "")
		if err != nil {
			t.Fatalf("request %d: expected no error, got: %v", i+1, err)
		}
	}
}

func TestRateLimiter_CheckIP_SixthBlocked(t *testing.T) {
	// п.16.1 ТЗ: 6-й запрос блокируется
	rdb, _ := newTestRedis(t)
	cfg := config.RateLimitConfig{
		IPPerMinute:   5,
		IPPerHour:     100,
		UserPerMinute: 100,
		UserPerHour:   100,
		SessionPerMin: 100,
		GlobalPerMin:  1000,
	}
	limiter := NewRateLimiter(rdb, cfg)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		if _, err := limiter.Check(ctx, "10.0.0.1", "", ""); err != nil {
			t.Fatalf("request %d unexpected error: %v", i+1, err)
		}
	}

	// 6-й должен вернуть ошибку rate limit
	_, err := limiter.Check(ctx, "10.0.0.1", "", "")
	if err == nil {
		t.Fatal("6th request: expected rate limit error, got nil")
	}
}

func TestRateLimiter_CheckIP_DifferentIPsIndependent(t *testing.T) {
	rdb, _ := newTestRedis(t)
	cfg := config.RateLimitConfig{
		IPPerMinute: 2, IPPerHour: 100,
		UserPerMinute: 100, UserPerHour: 100,
		SessionPerMin: 100, GlobalPerMin: 1000,
	}
	limiter := NewRateLimiter(rdb, cfg)
	ctx := context.Background()

	// Исчерпываем лимит для IP1
	for i := 0; i < 2; i++ {
		limiter.Check(ctx, "1.2.3.4", "", "") //nolint
	}
	_, err1 := limiter.Check(ctx, "1.2.3.4", "", "")
	if err1 == nil {
		t.Error("IP1 third request should be blocked")
	}

	// IP2 должен быть независим
	_, err2 := limiter.Check(ctx, "5.6.7.8", "", "")
	if err2 != nil {
		t.Errorf("IP2 first request should pass, got: %v", err2)
	}
}

func TestRateLimiter_CheckUser_Limits(t *testing.T) {
	rdb, _ := newTestRedis(t)
	cfg := config.RateLimitConfig{
		IPPerMinute: 100, IPPerHour: 1000,
		UserPerMinute: 3, UserPerHour: 100,
		SessionPerMin: 100, GlobalPerMin: 1000,
	}
	limiter := NewRateLimiter(rdb, cfg)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		if _, err := limiter.Check(ctx, "1.2.3.4", "user-abc", ""); err != nil {
			t.Fatalf("user request %d: unexpected error: %v", i+1, err)
		}
	}
	_, err := limiter.Check(ctx, "1.2.3.4", "user-abc", "")
	if err == nil {
		t.Fatal("4th user request should be blocked")
	}
}

func TestRateLimiter_IncrViolation_CountsCorrectly(t *testing.T) {
	rdb, _ := newTestRedis(t)
	cfg := config.RateLimitConfig{IPPerMinute: 100, IPPerHour: 1000, GlobalPerMin: 1000}
	limiter := NewRateLimiter(rdb, cfg)
	ctx := context.Background()

	for i := 1; i <= 5; i++ {
		count, err := limiter.IncrViolation(ctx, "ip:1.2.3.4")
		if err != nil {
			t.Fatalf("IncrViolation %d: unexpected error: %v", i, err)
		}
		if count != i {
			t.Errorf("IncrViolation %d: expected count %d, got %d", i, i, count)
		}
	}
}

func TestRateLimiter_LimitsReset_AfterTTL(t *testing.T) {
	rdb, mr := newTestRedis(t)
	cfg := config.RateLimitConfig{
		IPPerMinute: 2, IPPerHour: 100,
		UserPerMinute: 100, UserPerHour: 100,
		SessionPerMin: 100, GlobalPerMin: 1000,
	}
	limiter := NewRateLimiter(rdb, cfg)
	ctx := context.Background()

	// Исчерпываем лимит
	limiter.Check(ctx, "9.9.9.9", "", "") //nolint
	limiter.Check(ctx, "9.9.9.9", "", "") //nolint
	_, err := limiter.Check(ctx, "9.9.9.9", "", "")
	if err == nil {
		t.Fatal("should be blocked after limit")
	}

	// Перематываем время на 61 секунду вперёд в miniredis
	mr.FastForward(61 * time.Second)

	// Теперь должно пройти снова
	_, err = limiter.Check(ctx, "9.9.9.9", "", "")
	if err != nil {
		t.Errorf("after TTL reset: expected pass, got: %v", err)
	}
}

