package gin

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ikermy/capabilities-service/internal/config"
	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/ikermy/capabilities-service/internal/maintenance"
	"github.com/ikermy/capabilities-service/internal/ports"
)

// MaintenanceModeMiddleware — динамически проверяет флаг обслуживания (Приложение B ТЗ).
// Реагирует на PUT /admin/service в реальном времени через *maintenance.State.
func MaintenanceModeMiddleware(state *maintenance.State) gin.HandlerFunc {
	return func(c *gin.Context) {
		if state.IsEnabled() {
			msg := state.Message()
			if msg == "" {
				msg = "Service under maintenance"
			}
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, ErrorResponse{
				Code:    domain.ErrCodeServiceUnavailable,
				Message: msg,
			})
			return
		}
		c.Next()
	}
}

// AdminJWTMiddleware — защита Admin API (п.12.1 ТЗ).
func AdminJWTMiddleware(adminJWT string) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, ErrorResponse{
				Code:    "UNAUTHORIZED",
				Message: "missing or invalid authorization header",
			})
			return
		}
		token := strings.TrimPrefix(authHeader, "Bearer ")
		if token != adminJWT {
			c.AbortWithStatusJSON(http.StatusForbidden, ErrorResponse{
				Code:    "FORBIDDEN",
				Message: "invalid admin token",
			})
			return
		}
		c.Next()
	}
}

// CheckAuthMiddleware — извлекает userId из JWT или X-User-ID header (п.10.1 ТЗ).
// Не прерывает запрос при ошибке (открытый эндпоинт), но заполняет "userID" в контексте.
// Поддерживает два способа идентификации:
//  1. X-User-ID header от upstream gateway.
//  2. Поле sub из JWT (Bearer token) — base64-декодинг без верификации подписи.
func CheckAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Приоритет: X-User-ID header от upstream gateway.
		if userID := c.GetHeader("X-User-ID"); userID != "" {
			c.Set("userID", userID)
			c.Next()
			return
		}

		// Fallback: извлекаем sub из JWT без верификации подписи.
		// Сервис не является auth-провайдером — только читает identity для rate limiting.
		authHeader := c.GetHeader("Authorization")
		if strings.HasPrefix(authHeader, "Bearer ") {
			token := strings.TrimPrefix(authHeader, "Bearer ")
			if userID := extractSubFromJWT(token); userID != "" {
				c.Set("userID", userID)
			}
		}
		c.Next()
	}
}

// CaptchaMiddleware — Layer 1: hCaptcha (п.7.2 ТЗ).
func CaptchaMiddleware(verifier ports.CaptchaVerifier, enabled bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !enabled {
			c.Next()
			return
		}

		token := c.PostForm("captcha")
		if token == "" {
			RespondError(c, domain.NewCaptchaFailedError())
			c.Abort()
			return
		}

		if err := verifier.Verify(c.Request.Context(), token, c.ClientIP()); err != nil {
			RespondError(c, domain.NewCaptchaFailedError())
			c.Abort()
			return
		}
		c.Next()
	}
}

// RateLimitAndShadowBanMiddleware — Layer 2 & 4 & auto_pattern: Лимиты, Теневой бан и детектор ботов (п.7.2, п.8 ТЗ).
func RateLimitAndShadowBanMiddleware(
	limiter ports.RateLimiter,
	shadowBan ports.ShadowBanManager,
	events ports.EventPublisher,
	autoPattern ports.AutoPatternDetector,
	cfg config.FeatureFlags,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := c.ClientIP()
		sessionID := c.GetHeader("X-Session-ID")
		if sessionID == "" {
			sessionID = c.PostForm("sessionId")
		}
		userID := c.PostForm("userId")
		if jwtUser, exists := c.Get("userID"); exists {
			userID = jwtUser.(string)
		}

		identifiers := []string{"ip:" + ip}
		if userID != "" {
			identifiers = append(identifiers, "user:"+userID)
		}
		if sessionID != "" {
			identifiers = append(identifiers, "session:"+sessionID)
		}

		// 1. Проверяем Shadow Ban (п.8.4 ТЗ)
		if cfg.EnableShadowBan {
			if _, banned := shadowBan.IsBanned(c.Request.Context(), identifiers); banned {
				handleShadowBanned(c)
				c.Abort()
				return
			}
		}

		// 2. Детектор паттернов автоматизации (п.8.2 ТЗ: auto_pattern).
		if cfg.EnableShadowBan {
			for _, id := range identifiers {
				if detected, _ := autoPattern.RecordAndDetect(c.Request.Context(), id); detected {
					_ = shadowBan.Ban(c.Request.Context(), id, domain.ShadowBanReasonAutoPattern)
					_ = events.PublishShadowBanApplied(c.Request.Context(), domain.ShadowBanAppliedEvent{
						Identifier: id,
						Reason:     domain.ShadowBanReasonAutoPattern,
					})
					_ = events.PublishAbuseDetected(c.Request.Context(), domain.AbuseDetectedEvent{
						Type:       "auto_pattern",
						Identifier: id,
					})
					handleShadowBanned(c)
					c.Abort()
					return
				}
			}
		}

		// 3. Проверяем Rate Limits (п.7.3 ТЗ)
		// Если ENABLE_USER_LIMITS=false — не применяем user-лимиты (Приложение B ТЗ).
		rateLimitUserID := userID
		if !cfg.EnableUserLimits {
			rateLimitUserID = ""
		}
		limits, err := limiter.Check(c.Request.Context(), ip, rateLimitUserID, sessionID)
		if err != nil {
			// Нарушение лимита
			for _, id := range identifiers {
				count, _ := limiter.IncrViolation(c.Request.Context(), id)
				if count >= 5 && cfg.EnableShadowBan { // п.8.2: >5 за час → бан
					_ = shadowBan.Ban(c.Request.Context(), id, domain.ShadowBanReasonRateLimit)
					_ = events.PublishShadowBanApplied(c.Request.Context(), domain.ShadowBanAppliedEvent{
						Identifier: id,
						Reason:     domain.ShadowBanReasonRateLimit,
					})
				}
			}
			RespondError(c, err)
			c.Abort()
			return
		}

		// Сохраняем limits в контексте для ответа
		c.Set("limits", limits)

		c.Next()
	}
}

// handleShadowBanned — "притворяемся" что работаем (п.8.4 ТЗ).
func handleShadowBanned(c *gin.Context) {
	// 1. Искусственная задержка (3-8 секунд)
	// Используем time.NewTimer чтобы реагировать на отмену контекста
	delay := 3*time.Second + time.Duration(rand.Int63n(int64(5*time.Second)))
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-c.Request.Context().Done():
		return // клиент отключился
	case <-timer.C:
	}

	// 2. Возвращаем случайную "правдоподобную" ошибку
	errorsList := []struct {
		Code   int
		Status string
		Msg    string
	}{
		{http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "Service temporarily unavailable"},
		{http.StatusInternalServerError, "PROCESSING_ERROR", "Internal processing error"},
		{http.StatusUnprocessableEntity, "DECODE_FAILED", "Unable to decode barcode"},
		{http.StatusRequestTimeout, "TIMEOUT", "Request timeout"},
	}

	e := errorsList[rand.Intn(len(errorsList))]

	c.JSON(e.Code, ErrorResponse{
		Code:    e.Status,
		Message: e.Msg,
	})
}

// extractSubFromJWT декодирует payload JWT без верификации подписи и возвращает поле sub.
// Используется только для извлечения userId для rate limiting (не для auth).
func extractSubFromJWT(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	// base64url decode payload (part[1]).
	payload := parts[1]
	// Добавляем padding если нужно.
	switch len(payload) % 4 {
	case 2:
		payload += "=="
	case 3:
		payload += "="
	}
	decoded, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		// Пробуем RawURLEncoding (без padding).
		decoded, err = base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			return ""
		}
	}
	var claims map[string]interface{}
	if err := json.Unmarshal(decoded, &claims); err != nil {
		return ""
	}
	if sub, ok := claims["sub"].(string); ok {
		return sub
	}
	return ""
}

// HashCheckMiddleware — Layer 3: проверка hash изображения (п.4.1, п.7.4 ТЗ).
// Читает multipart-поле "image", вычисляет SHA-256 hash и блокирует повторную обработку.
// Сохраняет байты в контексте Gin ("imageData") — handler больше не читает тело повторно
// (multipart stream уже исчерпан после первого ReadAll).
// При 10+ повторах одного hash триггерит shadow ban (п.8.2 ТЗ: hash_abuse).
func HashCheckMiddleware(
	hashChecker ports.HashChecker,
	shadowBan ports.ShadowBanManager,
	events ports.EventPublisher,
	cfg config.FeatureFlags,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !cfg.EnableHashCheck {
			c.Next()
			return
		}

		// Читаем изображение из multipart.
		// После ParseMultipartForm данные кэшируются — повторные вызовы FormFile
		// вернут тот же file handle, но позиция чтения уже в конце.
		// Поэтому сохраняем байты в контексте для handler.
		file, _, err := c.Request.FormFile("image")
		if err != nil {
			// Нет файла — пусть handler вернёт свою ошибку.
			c.Next()
			return
		}
		imageData, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil {
			c.Next()
			return
		}

		// Сохраняем байты в контексте — handler прочитает отсюда.
		c.Set("imageData", imageData)

		userID := c.PostForm("userId")
		if jwtUser, exists := c.Get("userID"); exists {
			userID = jwtUser.(string)
		}

		// Проверяем счётчик повторов → shadow ban при превышении порога (п.8.2 ТЗ).
		if cfg.EnableShadowBan && userID != "" {
			count, _ := hashChecker.GetRepeatCount(c.Request.Context(), imageData, userID)
			if count >= 10 {
				identifier := "user:" + userID
				_ = shadowBan.Ban(c.Request.Context(), identifier, domain.ShadowBanReasonHashAbuse)
				_ = events.PublishShadowBanApplied(c.Request.Context(), domain.ShadowBanAppliedEvent{
					Identifier: identifier,
					Reason:     domain.ShadowBanReasonHashAbuse,
				})
				_ = events.PublishAbuseDetected(c.Request.Context(), domain.AbuseDetectedEvent{
					Type:       "hash_abuse",
					Identifier: identifier,
				})
				// После бана следующий middleware (IsBanned) поймает его при повторном запросе.
				// Текущий запрос блокируем ниже через hashChecker.Check.
			}
		}

		// Блокируем повторную обработку того же изображения (п.7.4 ТЗ).
		if err := hashChecker.Check(c.Request.Context(), imageData, userID); err != nil {
			_ = events.PublishVerifyFailed(c.Request.Context(), domain.VerifyFailedEvent{
				Reason: "hash_check_failed",
			})
			RespondError(c, err)
			c.Abort()
			return
		}

		c.Next()
	}
}
