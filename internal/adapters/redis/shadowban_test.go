package redis

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ikermy/capabilities-service/internal/domain"
)

// ─── ShadowBanManager Tests ───────────────────────────────────────────────────

func TestShadowBan_Ban_IsBanned(t *testing.T) {
	rdb, _ := newTestRedis(t)
	mgr := NewShadowBanManager(rdb,
		30*time.Minute, 10*time.Minute,
		time.Hour, 20*time.Minute,
		2*time.Hour, 30*time.Minute,
	)
	ctx := context.Background()

	if err := mgr.Ban(ctx, "ip:1.2.3.4", domain.ShadowBanReasonRateLimit); err != nil {
		t.Fatalf("Ban: unexpected error: %v", err)
	}

	info, banned := mgr.IsBanned(ctx, []string{"ip:1.2.3.4"})
	if !banned {
		t.Fatal("IsBanned: expected banned=true after Ban")
	}
	if info == nil {
		t.Fatal("IsBanned: expected non-nil ShadowBanInfo")
	}
	if info.Reason != domain.ShadowBanReasonRateLimit {
		t.Errorf("IsBanned: reason = %q, want %q", info.Reason, domain.ShadowBanReasonRateLimit)
	}
}

func TestShadowBan_Unban(t *testing.T) {
	rdb, _ := newTestRedis(t)
	mgr := NewShadowBanManager(rdb, time.Hour, 0, time.Hour, 0, time.Hour, 0)
	ctx := context.Background()

	_ = mgr.Ban(ctx, "user:alice", domain.ShadowBanReasonManual)

	if _, banned := mgr.IsBanned(ctx, []string{"user:alice"}); !banned {
		t.Fatal("expected banned before Unban")
	}
	if err := mgr.Unban(ctx, "user:alice"); err != nil {
		t.Fatalf("Unban: unexpected error: %v", err)
	}
	if _, banned := mgr.IsBanned(ctx, []string{"user:alice"}); banned {
		t.Fatal("expected not banned after Unban")
	}
}

func TestShadowBan_IsBanned_MultipleIdentifiers(t *testing.T) {
	rdb, _ := newTestRedis(t)
	mgr := NewShadowBanManager(rdb, time.Hour, 0, time.Hour, 0, time.Hour, 0)
	ctx := context.Background()

	_ = mgr.Ban(ctx, "ip:5.5.5.5", domain.ShadowBanReasonAutoPattern)

	// Должен найти бан по одному из идентификаторов
	_, banned := mgr.IsBanned(ctx, []string{"user:unknown", "ip:5.5.5.5", "session:xyz"})
	if !banned {
		t.Fatal("IsBanned: should find ban by second identifier")
	}
}

func TestShadowBan_IsBanned_NoBan(t *testing.T) {
	rdb, _ := newTestRedis(t)
	mgr := NewShadowBanManager(rdb, time.Hour, 0, time.Hour, 0, time.Hour, 0)
	ctx := context.Background()

	_, banned := mgr.IsBanned(ctx, []string{"ip:clean", "user:clean"})
	if banned {
		t.Fatal("IsBanned: expected false for unbanned identifiers")
	}
}

// TestShadowBan_JitterDuration — п.16.1 ТЗ: TTL должен варьироваться (разброс > 0).
func TestShadowBan_JitterDuration_HasVariance(t *testing.T) {
	rdb, mr := newTestRedis(t)
	mgr := NewShadowBanManager(rdb,
		30*time.Minute, 10*time.Minute, // rateLimit base=30m jitter=10m
		time.Hour, 20*time.Minute,
		2*time.Hour, 30*time.Minute,
	)
	ctx := context.Background()

	const iterations = 50
	seen := make(map[int64]bool)

	for i := 0; i < iterations; i++ {
		identifier := "ip:jitter-test"
		// Удаляем предыдущий бан перед каждой итерацией
		_ = mgr.Unban(ctx, identifier)

		if err := mgr.Ban(ctx, identifier, domain.ShadowBanReasonRateLimit); err != nil {
			t.Fatalf("iteration %d Ban error: %v", i, err)
		}

		// Читаем реальный TTL через miniredis
		ttl := mr.TTL("shadowban:" + identifier)
		seen[int64(ttl.Seconds())] = true
	}

	// Должны быть хотя бы 3 уникальных значения TTL (разброс ±10m)
	if len(seen) < 3 {
		t.Errorf("JitterDuration: expected variance in TTL, got only %d unique values: %v", len(seen), seen)
	}
}

func TestShadowBan_BanWithDuration(t *testing.T) {
	rdb, mr := newTestRedis(t)
	mgr := NewShadowBanManager(rdb, time.Hour, 0, time.Hour, 0, time.Hour, 0)
	ctx := context.Background()

	exactDuration := 2*time.Hour + 15*time.Minute
	if err := mgr.BanWithDuration(ctx, "user:exact", domain.ShadowBanReasonManual, exactDuration); err != nil {
		t.Fatalf("BanWithDuration: unexpected error: %v", err)
	}

	// Проверяем что TTL установлен корректно (±5 секунд погрешность)
	ttl := mr.TTL("shadowban:user:exact")
	diff := ttl - exactDuration
	if diff < -5*time.Second || diff > 5*time.Second {
		t.Errorf("BanWithDuration: TTL = %v, expected ~%v", ttl, exactDuration)
	}
}

func TestShadowBan_ListActive_ReturnsIdentifier(t *testing.T) {
	rdb, _ := newTestRedis(t)
	mgr := NewShadowBanManager(rdb, time.Hour, 0, time.Hour, 0, time.Hour, 0)
	ctx := context.Background()

	_ = mgr.Ban(ctx, "ip:11.22.33.44", domain.ShadowBanReasonHashAbuse)
	_ = mgr.Ban(ctx, "user:bob", domain.ShadowBanReasonManual)

	bans, err := mgr.ListActive(ctx)
	if err != nil {
		t.Fatalf("ListActive: unexpected error: %v", err)
	}
	if len(bans) != 2 {
		t.Fatalf("ListActive: expected 2 bans, got %d", len(bans))
	}

	identifiers := make(map[string]string)
	for _, b := range bans {
		identifiers[b.Identifier] = b.Reason
	}

	if identifiers["ip:11.22.33.44"] != domain.ShadowBanReasonHashAbuse {
		t.Errorf("ListActive: ip ban reason = %q, want %q", identifiers["ip:11.22.33.44"], domain.ShadowBanReasonHashAbuse)
	}
	if identifiers["user:bob"] != domain.ShadowBanReasonManual {
		t.Errorf("ListActive: user ban reason = %q, want %q", identifiers["user:bob"], domain.ShadowBanReasonManual)
	}
}

func TestShadowBan_Ban_StoresBannedAt(t *testing.T) {
	rdb, _ := newTestRedis(t)
	mgr := NewShadowBanManager(rdb, time.Hour, 0, time.Hour, 0, time.Hour, 0)
	ctx := context.Background()

	before := time.Now().Add(-time.Second)
	_ = mgr.Ban(ctx, "session:test", domain.ShadowBanReasonAutoPattern)
	after := time.Now().Add(time.Second)

	raw, err := rdb.Get(ctx, "shadowban:session:test").Bytes()
	if err != nil {
		t.Fatalf("Get ban data: %v", err)
	}
	var info domain.ShadowBanInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatalf("Unmarshal ban info: %v", err)
	}
	if info.BannedAt.Before(before) || info.BannedAt.After(after) {
		t.Errorf("BannedAt = %v, expected between %v and %v", info.BannedAt, before, after)
	}
	if info.Reason != domain.ShadowBanReasonAutoPattern {
		t.Errorf("Reason = %q, want %q", info.Reason, domain.ShadowBanReasonAutoPattern)
	}
}

// ─── HashChecker Tests ────────────────────────────────────────────────────────

func TestHashChecker_FirstCheck_Passes(t *testing.T) {
	rdb, _ := newTestRedis(t)
	checker := NewHashChecker(rdb, time.Hour)
	ctx := context.Background()

	img := []byte("test-image-data")
	if err := checker.Check(ctx, img, "user1"); err != nil {
		t.Errorf("first check should pass, got: %v", err)
	}
}

func TestHashChecker_SecondCheck_Blocked(t *testing.T) {
	rdb, _ := newTestRedis(t)
	checker := NewHashChecker(rdb, time.Hour)
	ctx := context.Background()

	img := []byte("duplicate-image")
	checker.Check(ctx, img, "user1") //nolint - first check

	if err := checker.Check(ctx, img, "user1"); err == nil {
		t.Error("second check for same image should be blocked")
	}
}

func TestHashChecker_DifferentUsers_Independent(t *testing.T) {
	rdb, _ := newTestRedis(t)
	checker := NewHashChecker(rdb, time.Hour)
	ctx := context.Background()

	img := []byte("shared-image")
	checker.Check(ctx, img, "user1") //nolint

	// user2 с тем же изображением должен пройти первый раз
	if err := checker.Check(ctx, img, "user2"); err != nil {
		t.Errorf("different user with same image: first check should pass, got: %v", err)
	}
}

func TestHashChecker_GetRepeatCount(t *testing.T) {
	rdb, _ := newTestRedis(t)
	checker := NewHashChecker(rdb, time.Hour)
	ctx := context.Background()

	img := []byte("counted-image")
	checker.Check(ctx, img, "user1") //nolint - 1
	checker.Check(ctx, img, "user1") //nolint - 2
	checker.Check(ctx, img, "user1") //nolint - 3

	count, err := checker.GetRepeatCount(ctx, img, "user1")
	if err != nil {
		t.Fatalf("GetRepeatCount: unexpected error: %v", err)
	}
	if count != 3 {
		t.Errorf("GetRepeatCount: expected 3, got %d", count)
	}
}

func TestHashChecker_GetRepeatCount_NoEntry(t *testing.T) {
	rdb, _ := newTestRedis(t)
	checker := NewHashChecker(rdb, time.Hour)
	ctx := context.Background()

	count, err := checker.GetRepeatCount(ctx, []byte("never-seen"), "user1")
	if err != nil {
		t.Fatalf("GetRepeatCount: unexpected error: %v", err)
	}
	if count != 0 {
		t.Errorf("GetRepeatCount: expected 0 for unseen image, got %d", count)
	}
}

