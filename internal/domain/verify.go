package domain

import "time"

// ─── п.10.1 POST /api/v1/verify ──────────────────────────────────────────────

// VerifyRequest — параметры запроса верификации (п.10.1 ТЗ).
// Изображение передаётся как multipart/form-data.
type VerifyRequest struct {
	ImageData    []byte // из multipart field "image"
	CaptchaToken string // из multipart field "captcha" — hCaptcha response
	UserID       string // опционально, из multipart field "userId" или JWT
	SessionID    string // из multipart field "sessionId" или X-Session-ID header
	IP           string // извлекается из запроса в хендлере
}

// DecodedBarcode — результат декодирования PDF417 (п.4.1 ТЗ).
type DecodedBarcode struct {
	RawData  string            `json:"rawData"`  // сырые данные из баркода
	Format   string            `json:"format"`   // "PDF417"
	Revision string            `json:"revision"` // определённая ревизия (e.g. "US_CA_08292017")
	Fields   map[string]string `json:"fields"`   // распарсенные поля для отображения (DAC→firstName и т.д.)
}

// RegeneratedBarcode — результат перегенерации (п.10.1 ТЗ).
type RegeneratedBarcode struct {
	ImageURL    string    `json:"imageUrl"`
	Watermarked bool      `json:"watermarked"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// LimitsInfo — информация об оставшихся лимитах для пользователя (п.10.1 ТЗ).
type LimitsInfo struct {
	Remaining int       `json:"remaining"`
	ResetsAt  time.Time `json:"resetsAt"`
}

// VerifyResponse — ответ POST /api/v1/verify 200 OK (п.10.1 ТЗ).
type VerifyResponse struct {
	Success     bool                `json:"success"`
	Decoded     *DecodedBarcode     `json:"decoded"`
	Regenerated *RegeneratedBarcode `json:"regenerated"`
	Limits      *LimitsInfo         `json:"limits"`
}

// ─── п.10.2 GET /api/v1/revisions ────────────────────────────────────────────

// RevisionListItem — элемент списка ревизий для demo (п.10.2 ТЗ).
type RevisionListItem struct {
	Name        string `json:"name"`        // "US_CA_08292017"
	DisplayName string `json:"displayName"` // "California Driver License (2017)"
	State       string `json:"state"`       // "CA"
	Country     string `json:"country"`     // "US"
}

// ─── п.6.2 Revision Config ────────────────────────────────────────────────────

// RevisionConfig — конфигурация ревизии (п.6.2 ТЗ).
// Получается от BFF /internal/revisions при старте (capabilities уточнения ТЗ §1.2).
type RevisionConfig struct {
	Name          string        `json:"name"`        // "US_CA_08292017"
	DisplayName   string        `json:"displayName"` // "California DL (2017)"
	State         string        `json:"state"`       // "CA"
	Country       string        `json:"country"`     // "US"
	EffectiveDate time.Time     `json:"effectiveDate"`
	Fields        []FieldConfig `json:"fields"`  // маппинг AAMVA-кодов для декодирования
	Enabled       bool          `json:"enabled"` // разрешена для demo
}

// FieldConfig — конфигурация поля ревизии (п.6.2 ТЗ).
// Code — AAMVA-код (DAC, DCS и т.д.), используется при декодировании Raw Text.
type FieldConfig struct {
	Name       string `json:"name"` // "firstName"
	Code       string `json:"code"` // "DAC" (AAMVA code)
	Required   bool   `json:"required"`
	MaxLength  int    `json:"maxLength"`
	Validation string `json:"validation"` // regex
}

// ─── п.8 Shadow Ban ──────────────────────────────────────────────────────────

// ShadowBanInfo — информация о активном shadow ban (п.8 ТЗ).
type ShadowBanInfo struct {
	Reason    string    `json:"reason"`
	BannedAt  time.Time `json:"bannedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// ShadowBanReason — причины shadow ban (п.8.2 ТЗ).
const (
	ShadowBanReasonRateLimit   = "rate_limit"   // превышение rate limit 5 раз за час
	ShadowBanReasonHashAbuse   = "hash_abuse"   // повторные одинаковые hash 10 раз
	ShadowBanReasonAutoPattern = "auto_pattern" // паттерн автоматизации
	ShadowBanReasonManual      = "manual"       // ручной бан администратором
)

// ─── п.13.1 Kafka Events ─────────────────────────────────────────────────────

// VerifyStartedEvent — capabilities.verify.started (п.13.1 ТЗ).
type VerifyStartedEvent struct {
	SessionID string `json:"sessionId"`
	IP        string `json:"ip"`
}

// VerifyCompletedEvent — capabilities.verify.completed (п.13.1 ТЗ).
type VerifyCompletedEvent struct {
	Revision string        `json:"revision"`
	Duration time.Duration `json:"duration"`
}

// VerifyFailedEvent — capabilities.verify.failed (п.13.1 ТЗ).
type VerifyFailedEvent struct {
	Reason string `json:"reason"`
}

// AbuseDetectedEvent — capabilities.abuse.detected (п.13.1 ТЗ).
type AbuseDetectedEvent struct {
	Type       string `json:"type"`
	Identifier string `json:"identifier"`
}

// ShadowBanAppliedEvent — capabilities.shadowban.applied (п.13.1 ТЗ).
type ShadowBanAppliedEvent struct {
	Identifier string        `json:"identifier"`
	Reason     string        `json:"reason"`
	Duration   time.Duration `json:"duration"`
}
