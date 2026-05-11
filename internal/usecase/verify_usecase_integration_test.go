package usecase_test

// Integration-тесты для VerifyUseCase (п.16.2 ТЗ).
// Используют inline-моки вместо реальных адаптеров — без Redis/S3/Kafka.
// Покрытие: Full flow, Rate limit enforcement, Shadow ban activation, BarcodeGen integration.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ikermy/capabilities-service/internal/config"
	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/ikermy/capabilities-service/internal/usecase"
)

// ─── inline mocks ─────────────────────────────────────────────────────────────

type intMockBff struct {
	url string
	err error
}

func (m *intMockBff) GenerateRaw(_ context.Context, _, _ string) (string, error) {
	return m.url, m.err
}
func (m *intMockBff) GetRevisions(_ context.Context) ([]domain.RevisionConfig, error) {
	return nil, nil
}
func (m *intMockBff) GetRevisionSchema(_ context.Context, _ string) ([]domain.FieldConfig, error) {
	return nil, nil
}

// ─────────────────────────────────────────────────────────────────────────────

type intMockRevisionStore struct {
	revisions []domain.RevisionConfig
}

func (m *intMockRevisionStore) Get(_ context.Context, name string) (domain.RevisionConfig, error) {
	for _, r := range m.revisions {
		if r.Name == name {
			return r, nil
		}
	}
	return domain.RevisionConfig{}, errors.New("revision not found")
}
func (m *intMockRevisionStore) List(_ context.Context) ([]domain.RevisionConfig, error) {
	return m.revisions, nil
}
func (m *intMockRevisionStore) Set(revisions []domain.RevisionConfig) {
	m.revisions = revisions
}

// ─────────────────────────────────────────────────────────────────────────────

type intMockRateLimiter struct {
	callCount int
	hardLimit int // первые hardLimit вызовов — OK; следующие — ошибка
}

func (m *intMockRateLimiter) Check(_ context.Context, _, _, _ string) (*domain.LimitsInfo, error) {
	m.callCount++
	if m.callCount > m.hardLimit {
		return nil, domain.NewRateLimitExceededError(time.Now().Add(time.Minute).Format(time.RFC3339), 0)
	}
	return &domain.LimitsInfo{Remaining: m.hardLimit - m.callCount + 1, ResetsAt: time.Now().Add(time.Minute)}, nil
}
func (m *intMockRateLimiter) IncrViolation(_ context.Context, _ string) (int, error) {
	return 0, nil
}

// ─────────────────────────────────────────────────────────────────────────────

// validAAMVA — минимальная корректная ANSI/AAMVA строка для тестов.
const validAAMVA = "ANSI 636026080102DL00410279ZA03200015DLDAQH71408696\nDCSPULLEY\nDACMICHELLE\n"

type intMockDecoder struct {
	result *domain.DecodedBarcode
	err    error
}

func (m *intMockDecoder) Decode(_ context.Context, _ []byte) (*domain.DecodedBarcode, error) {
	return m.result, m.err
}

// ─────────────────────────────────────────────────────────────────────────────

type intMockWatermark struct {
	bytes []byte
	err   error
}

func (m *intMockWatermark) ApplyToURL(_ context.Context, _ string) ([]byte, error) {
	return m.bytes, m.err
}

// ─────────────────────────────────────────────────────────────────────────────

type intMockStorage struct {
	uploadedURL string
	err         error
}

func (m *intMockStorage) Upload(_ context.Context, _ string, _ []byte, _ string) (string, error) {
	return m.uploadedURL, m.err
}

// ─────────────────────────────────────────────────────────────────────────────

type intMockEvents struct{ lastFailed string }

func (m *intMockEvents) PublishVerifyStarted(_ context.Context, _ domain.VerifyStartedEvent) error {
	return nil
}
func (m *intMockEvents) PublishVerifyCompleted(_ context.Context, _ domain.VerifyCompletedEvent) error {
	return nil
}
func (m *intMockEvents) PublishVerifyFailed(_ context.Context, e domain.VerifyFailedEvent) error {
	m.lastFailed = e.Reason
	return nil
}
func (m *intMockEvents) PublishAbuseDetected(_ context.Context, _ domain.AbuseDetectedEvent) error {
	return nil
}
func (m *intMockEvents) PublishShadowBanApplied(_ context.Context, _ domain.ShadowBanAppliedEvent) error {
	return nil
}

// ─── builder helper ───────────────────────────────────────────────────────────

type integrationDeps struct {
	bff       *intMockBff
	store     *intMockRevisionStore
	limiter   *intMockRateLimiter
	decoder   *intMockDecoder
	watermark *intMockWatermark
	storage   *intMockStorage
	events    *intMockEvents
	features  config.FeatureFlags
}

func defaultDeps() integrationDeps {
	rev := domain.RevisionConfig{
		Name:    "US_CA_08292017",
		Enabled: true,
		Fields: []domain.FieldConfig{
			{Name: "lastName", Code: "DCS"},
			{Name: "firstName", Code: "DAC"},
		},
	}
	return integrationDeps{
		bff:   &intMockBff{url: "https://cdn.example.com/demo/barcode.png"},
		store: &intMockRevisionStore{revisions: []domain.RevisionConfig{rev}},
		limiter: &intMockRateLimiter{hardLimit: 100}, // очень высокий лимит — не блокирует
		decoder: &intMockDecoder{result: &domain.DecodedBarcode{
			RawData: validAAMVA,
			Format:  "PDF417",
		}},
		watermark: &intMockWatermark{bytes: []byte("PNG_BYTES")},
		storage:   &intMockStorage{uploadedURL: "https://cdn.example.com/demo/wm_barcode.png"},
		events:    &intMockEvents{},
		features:  config.FeatureFlags{EnableWatermark: true},
	}
}

func buildUC(d integrationDeps) *usecase.VerifyUseCase {
	return usecase.NewVerifyUseCase(
		d.bff,
		d.store,
		d.limiter,
		d.decoder,
		d.watermark,
		d.storage,
		d.events,
		d.features,
	)
}

func defaultRequest() domain.VerifyRequest {
	return domain.VerifyRequest{
		ImageData: []byte("fake_image_bytes"),
		SessionID: "session-123",
		IP:        "10.0.0.1",
		UserID:    "user-42",
	}
}

// ─── Integration tests ────────────────────────────────────────────────────────

// TestIntegration_FullFlow — п.16.2: полный пайплайн upload→decode→generate→watermark.
func TestIntegration_FullFlow(t *testing.T) {
	d := defaultDeps()
	uc := buildUC(d)

	resp, err := uc.Execute(context.Background(), defaultRequest())
	if err != nil {
		t.Fatalf("FullFlow: expected no error, got: %v", err)
	}
	if !resp.Success {
		t.Error("FullFlow: expected success=true")
	}
	if resp.Decoded == nil {
		t.Fatal("FullFlow: decoded is nil")
	}
	if resp.Regenerated == nil {
		t.Fatal("FullFlow: regenerated is nil")
	}
	if !resp.Regenerated.Watermarked {
		t.Error("FullFlow: watermarked should be true when EnableWatermark=true")
	}
	if resp.Regenerated.ImageURL != d.storage.uploadedURL {
		t.Errorf("FullFlow: imageURL = %q, want %q", resp.Regenerated.ImageURL, d.storage.uploadedURL)
	}
	if resp.Limits == nil {
		t.Error("FullFlow: limits must not be nil")
	}
}

// TestIntegration_FullFlow_WatermarkDisabled — watermark не применяется когда флаг выключен.
func TestIntegration_FullFlow_WatermarkDisabled(t *testing.T) {
	d := defaultDeps()
	d.features.EnableWatermark = false
	uc := buildUC(d)

	resp, err := uc.Execute(context.Background(), defaultRequest())
	if err != nil {
		t.Fatalf("WatermarkDisabled: unexpected error: %v", err)
	}
	if resp.Regenerated.Watermarked {
		t.Error("WatermarkDisabled: watermarked should be false when EnableWatermark=false")
	}
	// URL должен приходить напрямую от BFF, без загрузки в хранилище
	if resp.Regenerated.ImageURL != d.bff.url {
		t.Errorf("WatermarkDisabled: imageURL = %q, want bff url %q", resp.Regenerated.ImageURL, d.bff.url)
	}
}

// TestIntegration_RateLimitEnforcement_FirstFivePass — первые 5 запросов проходят.
func TestIntegration_RateLimitEnforcement_FirstFivePass(t *testing.T) {
	d := defaultDeps()
	d.limiter = &intMockRateLimiter{hardLimit: 5}
	uc := buildUC(d)

	for i := 0; i < 5; i++ {
		_, err := uc.Execute(context.Background(), defaultRequest())
		if err != nil {
			t.Fatalf("request %d: expected pass, got: %v", i+1, err)
		}
	}
}

// TestIntegration_RateLimitEnforcement_SixthBlocked — 6-й запрос блокируется.
func TestIntegration_RateLimitEnforcement_SixthBlocked(t *testing.T) {
	d := defaultDeps()
	d.limiter = &intMockRateLimiter{hardLimit: 5}
	uc := buildUC(d)

	for i := 0; i < 5; i++ {
		uc.Execute(context.Background(), defaultRequest()) //nolint
	}

	_, err := uc.Execute(context.Background(), defaultRequest())
	if err == nil {
		t.Fatal("6th request: expected rate limit error, got nil")
	}
	var appErr *domain.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("6th request: expected *domain.AppError, got %T", err)
	}
	if appErr.Code != domain.ErrCodeRateLimitExceeded {
		t.Errorf("6th request: error code = %q, want %q", appErr.Code, domain.ErrCodeRateLimitExceeded)
	}
}

// TestIntegration_RateLimitEnforcement_ImmediateBlock — hardLimit=0 блокирует сразу.
func TestIntegration_RateLimitEnforcement_ImmediateBlock(t *testing.T) {
	d := defaultDeps()
	d.limiter = &intMockRateLimiter{hardLimit: 0}
	uc := buildUC(d)

	_, err := uc.Execute(context.Background(), defaultRequest())
	if err == nil {
		t.Fatal("ImmediateBlock: expected error on first request")
	}
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeRateLimitExceeded {
		t.Errorf("ImmediateBlock: want RATE_LIMIT_EXCEEDED, got %v", err)
	}
}

// TestIntegration_ShadowBanSignal_RateLimitFailed — событие VerifyFailed публикуется с reason="rate_limit".
func TestIntegration_ShadowBanSignal_RateLimitFailed(t *testing.T) {
	d := defaultDeps()
	d.limiter = &intMockRateLimiter{hardLimit: 0}
	uc := buildUC(d)

	uc.Execute(context.Background(), defaultRequest()) //nolint

	if d.events.lastFailed != "rate_limit" {
		t.Errorf("ShadowBanSignal: lastFailed = %q, want %q", d.events.lastFailed, "rate_limit")
	}
}

// TestIntegration_BarcodeGen_Unavailable — BFF недоступен → 503 SERVICE_UNAVAILABLE.
func TestIntegration_BarcodeGen_Unavailable(t *testing.T) {
	d := defaultDeps()
	d.bff = &intMockBff{err: errors.New("connection refused")}
	uc := buildUC(d)

	_, err := uc.Execute(context.Background(), defaultRequest())
	if err == nil {
		t.Fatal("BarcodeGenUnavailable: expected error")
	}
	var appErr *domain.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("BarcodeGenUnavailable: expected *domain.AppError, got %T", err)
	}
	if appErr.Code != domain.ErrCodeServiceUnavailable {
		t.Errorf("BarcodeGenUnavailable: code = %q, want %q", appErr.Code, domain.ErrCodeServiceUnavailable)
	}
}

// TestIntegration_BarcodeGen_Success — BFF возвращает URL → он попадает в ответ.
func TestIntegration_BarcodeGen_Success(t *testing.T) {
	d := defaultDeps()
	d.features.EnableWatermark = false // без watermark чтобы URL от BFF не заменился
	expectedURL := "https://cdn.example.com/demo/test_barcode.png"
	d.bff = &intMockBff{url: expectedURL}
	uc := buildUC(d)

	resp, err := uc.Execute(context.Background(), defaultRequest())
	if err != nil {
		t.Fatalf("BarcodeGenSuccess: unexpected error: %v", err)
	}
	if resp.Regenerated.ImageURL != expectedURL {
		t.Errorf("BarcodeGenSuccess: imageURL = %q, want %q", resp.Regenerated.ImageURL, expectedURL)
	}
}

// TestIntegration_DecodeFailed — ошибка декодирования → DECODE_FAILED.
func TestIntegration_DecodeFailed(t *testing.T) {
	d := defaultDeps()
	d.decoder = &intMockDecoder{err: errors.New("no barcode found")}
	uc := buildUC(d)

	_, err := uc.Execute(context.Background(), defaultRequest())
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeDecodeFailed {
		t.Errorf("DecodeFailed: want DECODE_FAILED, got %v", err)
	}
}

// TestIntegration_UnsupportedRevision — ревизия не найдена → UNSUPPORTED_REVISION.
func TestIntegration_UnsupportedRevision(t *testing.T) {
	d := defaultDeps()
	d.store = &intMockRevisionStore{revisions: []domain.RevisionConfig{}} // пустой список
	uc := buildUC(d)

	_, err := uc.Execute(context.Background(), defaultRequest())
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeUnsupportedRevision {
		t.Errorf("UnsupportedRevision: want UNSUPPORTED_REVISION, got %v", err)
	}
}

