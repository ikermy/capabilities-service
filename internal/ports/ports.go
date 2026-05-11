package ports

import (
	"context"
	"time"

	"github.com/ikermy/capabilities-service/internal/domain"
)

// BffClient — порт для взаимодействия с BFF Service (capabilities уточнения ТЗ §1.3, fix_for_services.md §2.2).
// Capabilities НЕ вызывает BarcodeGen напрямую — генерация проксируется через BFF.
type BffClient interface {
	// GenerateRaw — POST BFF /internal/v1/capabilities/generate-raw.
	// Принимает нормализованную ANSI-строку, возвращает imageUrl готового баркода.
	// Биллинг не списывается — демо-генерация (capabilities уточнения ТЗ §4 п.5).
	GenerateRaw(ctx context.Context, normalizedRaw, format string) (string, error)

	// GetRevisions — GET BFF /internal/revisions.
	// Источник правды для списка ревизий (capabilities уточнения ТЗ §1.2).
	GetRevisions(ctx context.Context) ([]domain.RevisionConfig, error)

	// GetRevisionSchema — GET BFF /internal/revisions/:revision/schema.
	// Детальная схема полей для AAMVA-маппинга при декодировании (capabilities уточнения ТЗ §1.2).
	GetRevisionSchema(ctx context.Context, revision string) ([]domain.FieldConfig, error)
}

// ImageStorage — порт для сохранения изображений в S3/CDN (п.4.2 ТЗ).
type ImageStorage interface {
	// Upload сохраняет изображение и возвращает публичный URL.
	// Биллинг/TTL должны настраиваться на уровне S3 (Lifecycle Policy).
	Upload(ctx context.Context, filename string, data []byte, contentType string) (string, error)
}

// RevisionStore — порт хранения и получения конфигурации ревизий (п.6 ТЗ).
// Инициализируется из BFF при старте; fallback — Redis-кэш (п.6.3 ТЗ).
type RevisionStore interface {
	// Get возвращает конфигурацию ревизии по имени.
	// Возвращает ошибку если ревизия не найдена или не включена для demo.
	Get(ctx context.Context, name string) (domain.RevisionConfig, error)
	// List возвращает все ревизии, разрешённые для demo (enabled=true).
	List(ctx context.Context) ([]domain.RevisionConfig, error)
	// Set сохраняет список ревизий (вызывается при инициализации).
	Set(revisions []domain.RevisionConfig)
}

// RateLimiter — порт проверки rate limits (п.7.3 ТЗ).
// Реализован через Redis INCR+EXPIRE (Приложение A ТЗ).
type RateLimiter interface {
	// Check проверяет все лимиты: IP, user, session, global.
	// Возвращает AppError RATE_LIMIT_EXCEEDED если любой лимит превышен.
	// Возвращает информацию об оставшихся лимитах для ответа клиенту.
	Check(ctx context.Context, ip, userID, sessionID string) (*domain.LimitsInfo, error)

	// IncrViolation фиксирует нарушение лимита для последующего shadow ban (п.8.2 ТЗ).
	// При достижении порога 5 нарушений за час — триггер для ShadowBanManager.Ban.
	IncrViolation(ctx context.Context, identifier string) (int, error)
}

// HashChecker — порт проверки повторной обработки изображений (п.7.4 ТЗ).
// Ключ: hash:{userId}:{sha256(imageData)} — Приложение A ТЗ.
type HashChecker interface {
	// Check проверяет, обрабатывали ли это изображение недавно.
	// Если нет — запоминает hash с TTL (HASH_CHECK_TTL, default 1h).
	// Считает количество повторений для shadow ban (п.8.2 ТЗ: 10 повторов → бан).
	Check(ctx context.Context, imageData []byte, userID string) error

	// GetRepeatCount возвращает количество повторных загрузок одного hash пользователем.
	GetRepeatCount(ctx context.Context, imageData []byte, userID string) (int, error)
}

// ShadowBanManager — порт управления shadow ban (п.8 ТЗ).
// Ключ: shadowban:{identifier} — Приложение A ТЗ.
type ShadowBanManager interface {
	// IsBanned проверяет, забанен ли пользователь по любому из идентификаторов.
	// Идентификаторы: "ip:{ip}", "user:{userId}", "session:{sessionId}".
	IsBanned(ctx context.Context, identifiers []string) (*domain.ShadowBanInfo, bool)

	// Ban добавляет пользователя в shadow ban с нечётким временем (п.8.3 ТЗ).
	// reason: ShadowBanReasonRateLimit | ShadowBanReasonHashAbuse | ShadowBanReasonManual.
	Ban(ctx context.Context, identifier, reason string) error

	// BanWithDuration добавляет пользователя в shadow ban с явной продолжительностью (Admin API п.11.2 ТЗ).
	BanWithDuration(ctx context.Context, identifier, reason string, duration time.Duration) error

	// Unban снимает shadow ban (для Admin API DELETE /admin/shadow-bans/:id, п.11.2 ТЗ).
	Unban(ctx context.Context, identifier string) error

	// ListActive возвращает список активных банов для Admin API GET /admin/shadow-bans (п.11.2 ТЗ).
	// Возвращает domain.ShadowBanEntry с заполненным Identifier.
	ListActive(ctx context.Context) ([]domain.ShadowBanEntry, error)
}

// CaptchaVerifier — порт верификации hCaptcha (п.7.2 Layer 1 ТЗ).
type CaptchaVerifier interface {
	// Verify проверяет hCaptcha token у провайдера (hcaptcha.com/siteverify).
	// Возвращает AppError CAPTCHA_FAILED при невалидном токене.
	Verify(ctx context.Context, token, remoteIP string) error
}

// PDF417Decoder — порт декодирования PDF417 баркода (п.4.1 ТЗ).
type PDF417Decoder interface {
	// Decode декодирует изображение и возвращает сырые данные.
	// Engine: zxing (п.3.1 ТЗ).
	Decode(ctx context.Context, imageData []byte) (*domain.DecodedBarcode, error)
}

// WatermarkApplier — порт нанесения watermark на изображение (п.9 ТЗ).
type WatermarkApplier interface {
	// ApplyToURL скачивает изображение по URL, накладывает watermark, возвращает PNG bytes.
	// Типы: text overlay "DEMO - barcode.site" + diagonal stripe + reduced quality (п.9.2 ТЗ).
	ApplyToURL(ctx context.Context, imageURL string) ([]byte, error)
}

// EventPublisher — порт публикации Kafka-событий (п.13.1 ТЗ).
// Топики: capabilities.verify.started, capabilities.verify.completed,
//         capabilities.verify.failed, capabilities.abuse.detected, capabilities.shadowban.applied.
type EventPublisher interface {
	PublishVerifyStarted(ctx context.Context, event domain.VerifyStartedEvent) error
	PublishVerifyCompleted(ctx context.Context, event domain.VerifyCompletedEvent) error
	PublishVerifyFailed(ctx context.Context, event domain.VerifyFailedEvent) error
	PublishAbuseDetected(ctx context.Context, event domain.AbuseDetectedEvent) error
	PublishShadowBanApplied(ctx context.Context, event domain.ShadowBanAppliedEvent) error
}

// AdminConfigStore — порт хранения runtime-конфигурации для Admin API (п.11.2 ТЗ).
// Позволяет обновлять rate limits и настройки watermark без перезапуска.
type AdminConfigStore interface {
	GetRateLimitConfig(ctx context.Context) (domain.RateLimitAdminConfig, error)
	SetRateLimitConfig(ctx context.Context, cfg domain.RateLimitAdminConfig) error
	GetServiceConfig(ctx context.Context) (domain.ServiceAdminConfig, error)
	SetServiceConfig(ctx context.Context, cfg domain.ServiceAdminConfig) error
}

// AutoPatternDetector — порт детектора паттернов автоматизации (п.8.2 ТЗ).
// Анализирует временные интервалы между запросами и burst-частоту.
// При обнаружении паттерна бота — триггер для ShadowBanManager.Ban с reason auto_pattern.
type AutoPatternDetector interface {
	// RecordAndDetect записывает запрос и возвращает true если обнаружен паттерн автоматизации.
	// identifier: "ip:{ip}", "user:{userId}", "session:{sessionId}".
	RecordAndDetect(ctx context.Context, identifier string) (bool, error)
}

