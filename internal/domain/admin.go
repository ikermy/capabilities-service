package domain

// ─── п.11.2 Admin API ─────────────────────────────────────────────────────────

// RateLimitAdminConfig — конфиг rate limits для Admin API GET/PUT /admin/config/rate-limit (п.11.2 ТЗ).
type RateLimitAdminConfig struct {
	IPPerMinute   int `json:"ipPerMinute"`
	IPPerHour     int `json:"ipPerHour"`
	UserPerMinute int `json:"userPerMinute"`
	UserPerHour   int `json:"userPerHour"`
}

// ServiceAdminConfig — конфиг сервиса для Admin API PUT /admin/service (п.11.2 ТЗ).
type ServiceAdminConfig struct {
	Enabled            bool   `json:"enabled"`
	MaintenanceMode    bool   `json:"maintenanceMode"`
	MaintenanceMessage string `json:"maintenanceMessage,omitempty"`
}

// AdminConfigResponse — полный ответ GET /admin/config (п.11.2 ТЗ).
type AdminConfigResponse struct {
	RateLimit  RateLimitAdminConfig  `json:"rateLimit"`
	ShadowBan  ShadowBanAdminConfig  `json:"shadowBan"`
	Watermark  WatermarkAdminConfig  `json:"watermark"`
	Service    ServiceAdminConfig    `json:"service"`
}

// ShadowBanAdminConfig — секция shadow ban в /admin/config (п.11.2 ТЗ).
type ShadowBanAdminConfig struct {
	Enabled   bool                       `json:"enabled"`
	Durations map[string]BanDurationJSON `json:"durations"`
}

// BanDurationJSON — сериализуемая пара base+jitter (п.8.3 ТЗ).
type BanDurationJSON struct {
	Base   string `json:"base"`   // "30m"
	Jitter string `json:"jitter"` // "10m"
}

// WatermarkAdminConfig — секция watermark в /admin/config (п.11.2 ТЗ).
type WatermarkAdminConfig struct {
	Text    string `json:"text"`
	Enabled bool   `json:"enabled"`
}

// ShadowBanEntry — запись в списке активных банов GET /admin/shadow-bans (п.11.2 ТЗ).
type ShadowBanEntry struct {
	Identifier string `json:"identifier"`
	Reason     string `json:"reason"`
	BannedAt   string `json:"bannedAt"`
	ExpiresAt  string `json:"expiresAt"`
}

// ManualBanRequest — тело POST /admin/shadow-bans (п.11.2 ТЗ).
type ManualBanRequest struct {
	Identifier string `json:"identifier" binding:"required"`
	Reason     string `json:"reason"`
	Duration   string `json:"duration" binding:"required"` // "24h"
}

