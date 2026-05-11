package config

import (
	"os"
	"strconv"
	"time"
)

// Имена переменных окружения (п.14.1 ТЗ).
const (
	// Server
	EnvPort = "PORT"
	EnvEnv  = "ENV"

	// BFF — источник ревизий и генерации (capabilities уточнения ТЗ §2.1, §2.2).
	// Capabilities НЕ вызывает BarcodeGen напрямую — всё через BFF /internal/*.
	EnvBFFURL      = "BFF_URL"
	EnvInternalJWT = "INTERNAL_JWT" // shared secret, совпадает с INTERNAL_SERVICE_JWT BFF

	// Redis — rate limits, shadow ban, hash cache (п.14.1 ТЗ).
	EnvRedisURL = "REDIS_URL"

	// hCaptcha (п.7.2 Layer 1 ТЗ).
	EnvHCaptchaSecret = "HCAPTCHA_SECRET"

	// Admin JWT — защита /admin/* (п.12.1 ТЗ).
	EnvAdminJWT = "ADMIN_JWT"

	// Rate Limits (п.7.3 ТЗ).
	EnvRateLimitIPPerMinute      = "RATE_LIMIT_IP_PER_MINUTE"
	EnvRateLimitIPPerHour        = "RATE_LIMIT_IP_PER_HOUR"
	EnvRateLimitUserPerMinute    = "RATE_LIMIT_USER_PER_MINUTE"
	EnvRateLimitUserPerHour      = "RATE_LIMIT_USER_PER_HOUR"
	EnvRateLimitSessionPerMinute = "RATE_LIMIT_SESSION_PER_MINUTE" // п.7.3 ТЗ
	EnvRateLimitGlobalPerMin     = "RATE_LIMIT_GLOBAL_PER_MINUTE"

	// Shadow Ban (п.8 ТЗ).
	EnvShadowBanRateLimitBase    = "SHADOWBAN_RATE_LIMIT_BASE"
	EnvShadowBanRateLimitJitter  = "SHADOWBAN_RATE_LIMIT_JITTER"
	EnvShadowBanHashAbuseBase    = "SHADOWBAN_HASH_ABUSE_BASE"
	EnvShadowBanHashAbuseJitter  = "SHADOWBAN_HASH_ABUSE_JITTER"
	EnvShadowBanAutoPatternBase  = "SHADOWBAN_AUTO_PATTERN_BASE"
	EnvShadowBanAutoPatternJitter = "SHADOWBAN_AUTO_PATTERN_JITTER"

	// Watermark (п.9 ТЗ).
	EnvWatermarkText    = "WATERMARK_TEXT"
	EnvWatermarkEnabled = "WATERMARK_ENABLED"

	// Hash Check (п.7.4 ТЗ).
	EnvHashCheckTTL = "HASH_CHECK_TTL"

	// S3 Storage (для watermarked картинок).
	EnvS3Endpoint  = "S3_ENDPOINT"
	EnvS3Region    = "S3_REGION"
	EnvS3Bucket    = "S3_BUCKET"
	EnvS3AccessKey = "S3_ACCESS_KEY"
	EnvS3SecretKey = "S3_SECRET_KEY"
	EnvS3PublicURL = "S3_PUBLIC_URL"

	// Feature Flags (Приложение B ТЗ).
	EnvEnableShadowBan  = "ENABLE_SHADOW_BAN"
	EnvEnableHashCheck  = "ENABLE_HASH_CHECK"
	EnvEnableCaptcha    = "ENABLE_CAPTCHA"
	EnvEnableWatermark  = "ENABLE_WATERMARK"
	EnvEnableUserLimits = "ENABLE_USER_LIMITS"
	EnvMaintenanceMode  = "MAINTENANCE_MODE"

	// Kafka (п.13.1 ТЗ).
	EnvKafkaBrokers = "KAFKA_BROKERS"
	EnvKafkaGroupID = "KAFKA_GROUP_ID"
)

// RateLimitConfig — лимиты запросов по IP, пользователю, сессии (п.7.3 ТЗ).
type RateLimitConfig struct {
	IPPerMinute   int // 5
	IPPerHour     int // 20
	UserPerMinute int // 10
	UserPerHour   int // 50
	SessionPerMin int // 5
	GlobalPerMin  int // 100
}

// BanDuration — базовая длительность и jitter для shadow ban (п.8.3 ТЗ).
// Нечёткое время: фиксированное значение позволяет злоумышленнику вычислить когда бан снимется.
type BanDuration struct {
	Base   time.Duration
	Jitter time.Duration
}

// ShadowBanDurations — длительности по причине бана (п.8.2 ТЗ).
type ShadowBanDurations struct {
	// RateLimit — превышение rate limit 5 раз за час → 30 мин ± 10 мин (п.8.2 ТЗ).
	RateLimit BanDuration
	// HashAbuse — повторные одинаковые hash 10 раз → 1 час ± 20 мин (п.8.2 ТЗ).
	HashAbuse BanDuration
	// AutoPattern — паттерн автоматизации → 2 часа ± 30 мин (п.8.2 ТЗ).
	AutoPattern BanDuration
}

// WatermarkConfig — параметры нанесения watermark (п.9.3 ТЗ).
type WatermarkConfig struct {
	Text     string  // "DEMO - barcode.site"
	FontSize float64 // 24
	Opacity  float64 // 0.5
	Angle    float64 // -30 degrees
	Color    string  // "#FF0000"
	Position string  // "diagonal" | "center" | "corner"
	Enabled  bool
}

// FeatureFlags — флаги включения/выключения функций (Приложение B ТЗ).
type FeatureFlags struct {
	EnableShadowBan  bool // ENABLE_SHADOW_BAN (default: true)
	EnableHashCheck  bool // ENABLE_HASH_CHECK (default: true)
	EnableCaptcha    bool // ENABLE_CAPTCHA (default: true)
	EnableWatermark  bool // ENABLE_WATERMARK (default: true)
	EnableUserLimits bool // ENABLE_USER_LIMITS (default: true)
}

// S3Config — настройки загрузки результатов.
type S3Config struct {
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	PublicURL string
}

// Kafka — настройки Kafka для публикации событий (п.13.1 ТЗ).
type Kafka struct {
	Brokers string
	GroupID string
}

// Config — runtime-конфигурация Capabilities Service из ENV (п.14.1 ТЗ).
type Config struct {
	Port            string
	Env             string
	BFFURL          string
	InternalJWT     string
	AdminJWT        string
	RedisURL        string
	HCaptchaSecret  string
	MaintenanceMode bool
	HashCheckTTL    time.Duration
	RateLimit       RateLimitConfig
	ShadowBan       ShadowBanDurations
	Watermark       WatermarkConfig
	Features        FeatureFlags
	Kafka           Kafka
	S3              S3Config
}

func Load() Config {
	return Config{
		Port:            getEnv(EnvPort, "8080"),
		Env:             getEnv(EnvEnv, "development"),
		BFFURL:          getEnv(EnvBFFURL, "http://bff:8080"),
		InternalJWT:     getEnv(EnvInternalJWT, "dev-internal-token"),
		AdminJWT:        getEnv(EnvAdminJWT, "dev-admin-token"),
		RedisURL:        getEnv(EnvRedisURL, ""),
		HCaptchaSecret:  getEnv(EnvHCaptchaSecret, ""),
		MaintenanceMode: getEnvBool(EnvMaintenanceMode, false),
		HashCheckTTL:    getEnvDuration(EnvHashCheckTTL, time.Hour),

		RateLimit: RateLimitConfig{
			IPPerMinute:   getEnvInt(EnvRateLimitIPPerMinute, 5),
			IPPerHour:     getEnvInt(EnvRateLimitIPPerHour, 20),
			UserPerMinute: getEnvInt(EnvRateLimitUserPerMinute, 10),
			UserPerHour:   getEnvInt(EnvRateLimitUserPerHour, 50),
			SessionPerMin: getEnvInt(EnvRateLimitSessionPerMinute, 5),
			GlobalPerMin:  getEnvInt(EnvRateLimitGlobalPerMin, 100),
		},

		// Shadow ban: нечёткое время бана (п.8.3 ТЗ).
		ShadowBan: ShadowBanDurations{
			RateLimit:   BanDuration{Base: getEnvDuration(EnvShadowBanRateLimitBase, 30*time.Minute), Jitter: getEnvDuration(EnvShadowBanRateLimitJitter, 10*time.Minute)},
			HashAbuse:   BanDuration{Base: getEnvDuration(EnvShadowBanHashAbuseBase, time.Hour), Jitter: getEnvDuration(EnvShadowBanHashAbuseJitter, 20*time.Minute)},
			AutoPattern: BanDuration{Base: getEnvDuration(EnvShadowBanAutoPatternBase, 2*time.Hour), Jitter: getEnvDuration(EnvShadowBanAutoPatternJitter, 30*time.Minute)},
		},

		Watermark: WatermarkConfig{
			Text:     getEnv(EnvWatermarkText, "DEMO - barcode.site"),
			FontSize: 24,
			Opacity:  0.5,
			Angle:    -30,
			Color:    "#FF0000",
			Position: "diagonal",
			Enabled:  getEnvBool(EnvWatermarkEnabled, true),
		},

		// Feature flags: порядок включения при деплое — Приложение B.3 ТЗ.
		Features: FeatureFlags{
			EnableShadowBan:  getEnvBool(EnvEnableShadowBan, true),
			EnableHashCheck:  getEnvBool(EnvEnableHashCheck, true),
			EnableCaptcha:    getEnvBool(EnvEnableCaptcha, true),
			EnableWatermark:  getEnvBool(EnvEnableWatermark, true),
			EnableUserLimits: getEnvBool(EnvEnableUserLimits, true),
		},

		Kafka: Kafka{
			Brokers: getEnv(EnvKafkaBrokers, ""),
			GroupID: getEnv(EnvKafkaGroupID, "capabilities-service"),
		},

		S3: S3Config{
			Endpoint:  getEnv(EnvS3Endpoint, ""),
			Region:    getEnv(EnvS3Region, "us-east-1"),
			Bucket:    getEnv(EnvS3Bucket, "barcodes-demo"),
			AccessKey: getEnv(EnvS3AccessKey, ""),
			SecretKey: getEnv(EnvS3SecretKey, ""),
			PublicURL: getEnv(EnvS3PublicURL, "https://cdn.example.com/demo"),
		},
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return parsed
}

func getEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return parsed
}

// getEnvDuration читает значение в формате Go duration string (e.g. "30m", "1h").
func getEnvDuration(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}






