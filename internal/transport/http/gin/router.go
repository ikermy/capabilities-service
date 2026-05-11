package gin

import (
	"github.com/gin-gonic/gin"
	"github.com/ikermy/capabilities-service/internal/config"
	"github.com/ikermy/capabilities-service/internal/maintenance"
	"github.com/ikermy/capabilities-service/internal/ports"
	"github.com/ikermy/capabilities-service/internal/usecase"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// SetupRouter настраивает все маршруты и middleware (п.3.2, п.10.1 ТЗ).
func SetupRouter(
	cfg config.Config,
	uc *usecase.VerifyUseCase,
	revisionStore ports.RevisionStore,
	limiter ports.RateLimiter,
	shadowBan ports.ShadowBanManager,
	hashChecker ports.HashChecker,
	captcha ports.CaptchaVerifier,
	events ports.EventPublisher,
	adminConfig ports.AdminConfigStore,
	maintState *maintenance.State,
	autoPattern ports.AutoPatternDetector,
) *gin.Engine {

	r := gin.New()
	r.Use(gin.Recovery())
	// В реальной реализации добавить Logger middleware

	// Maintenance Mode — динамический, реагирует на PUT /admin/service (п.11.2 ТЗ)
	r.Use(MaintenanceModeMiddleware(maintState))

	// Prometheus Metrics (п.15.1 ТЗ: capabilities_requests_total)
	// В реальной реализации написать middleware для счетчика запросов

	// Handlers
	verifyHandler := NewVerifyHandler(uc, revisionStore)
	adminHandler := NewAdminHandler(adminConfig, shadowBan, maintState, cfg)

	// API v1
	v1 := r.Group("/api/v1")
	{
		// /verify (п.10.1 ТЗ): Captcha → Auth → RateLimit+ShadowBan → HashCheck → Handler
		v1.POST("/verify",
			CaptchaMiddleware(captcha, cfg.Features.EnableCaptcha),
			CheckAuthMiddleware(),
			RateLimitAndShadowBanMiddleware(limiter, shadowBan, events, autoPattern, cfg.Features),
			HashCheckMiddleware(hashChecker, shadowBan, events, cfg.Features),
			verifyHandler.Verify,
		)

		// /revisions (п.10.2 ТЗ): публичный, без лимитов
		v1.GET("/revisions", verifyHandler.GetRevisions)
	}

	// Admin API (п.11 ТЗ): защита Admin JWT
	admin := r.Group("/admin")
	admin.Use(AdminJWTMiddleware(cfg.AdminJWT))
	{
		admin.GET("/config", adminHandler.GetConfig)
		admin.PUT("/config/rate-limit", adminHandler.UpdateRateLimit)
		admin.GET("/shadow-bans", adminHandler.ListShadowBans)
		admin.POST("/shadow-bans", adminHandler.AddShadowBan)
		admin.DELETE("/shadow-bans/:identifier", adminHandler.DeleteShadowBan)
		admin.PUT("/service", adminHandler.UpdateService)
	}

	// Observability
	r.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	return r
}
