package gin

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ikermy/capabilities-service/internal/config"
	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/ikermy/capabilities-service/internal/maintenance"
	"github.com/ikermy/capabilities-service/internal/ports"
)

type AdminHandler struct {
	configStore ports.AdminConfigStore
	shadowBan   ports.ShadowBanManager
	maintState  *maintenance.State
	cfg         config.Config
}

func NewAdminHandler(
	configStore ports.AdminConfigStore,
	shadowBan ports.ShadowBanManager,
	maintState *maintenance.State,
	cfg config.Config,
) *AdminHandler {
	return &AdminHandler{
		configStore: configStore,
		shadowBan:   shadowBan,
		maintState:  maintState,
		cfg:         cfg,
	}
}

// GetConfig — GET /admin/config (п.11.2 ТЗ)
func (h *AdminHandler) GetConfig(c *gin.Context) {
	ctx := c.Request.Context()

	rl, err := h.configStore.GetRateLimitConfig(ctx)
	if err != nil {
		RespondError(c, domain.NewInternalError(err.Error()))
		return
	}

	svc, err := h.configStore.GetServiceConfig(ctx)
	if err != nil {
		RespondError(c, domain.NewInternalError(err.Error()))
		return
	}

	resp := domain.AdminConfigResponse{
		RateLimit: rl,
		Service:   svc,
		ShadowBan: domain.ShadowBanAdminConfig{
			Enabled: h.cfg.Features.EnableShadowBan,
			Durations: map[string]domain.BanDurationJSON{
				domain.ShadowBanReasonRateLimit: {
					Base:   h.cfg.ShadowBan.RateLimit.Base.String(),
					Jitter: h.cfg.ShadowBan.RateLimit.Jitter.String(),
				},
				domain.ShadowBanReasonHashAbuse: {
					Base:   h.cfg.ShadowBan.HashAbuse.Base.String(),
					Jitter: h.cfg.ShadowBan.HashAbuse.Jitter.String(),
				},
				domain.ShadowBanReasonAutoPattern: {
					Base:   h.cfg.ShadowBan.AutoPattern.Base.String(),
					Jitter: h.cfg.ShadowBan.AutoPattern.Jitter.String(),
				},
			},
		},
		Watermark: domain.WatermarkAdminConfig{
			Enabled: h.cfg.Features.EnableWatermark,
			Text:    h.cfg.Watermark.Text,
		},
	}
	c.JSON(http.StatusOK, resp)
}

// UpdateRateLimit — PUT /admin/config/rate-limit (п.11.2 ТЗ)
func (h *AdminHandler) UpdateRateLimit(c *gin.Context) {
	var req domain.RateLimitAdminConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError(err.Error()))
		return
	}
	if err := h.configStore.SetRateLimitConfig(c.Request.Context(), req); err != nil {
		RespondError(c, domain.NewInternalError(err.Error()))
		return
	}
	c.Status(http.StatusOK)
}

// ListShadowBans — GET /admin/shadow-bans (п.11.2 ТЗ)
func (h *AdminHandler) ListShadowBans(c *gin.Context) {
	bans, err := h.shadowBan.ListActive(c.Request.Context())
	if err != nil {
		RespondError(c, domain.NewInternalError("failed to list shadow bans"))
		return
	}

	if bans == nil {
		bans = []domain.ShadowBanEntry{}
	}

	c.JSON(http.StatusOK, gin.H{
		"bans":  bans,
		"total": len(bans),
	})
}

// AddShadowBan — POST /admin/shadow-bans (п.11.2 ТЗ)
func (h *AdminHandler) AddShadowBan(c *gin.Context) {
	var req domain.ManualBanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError(err.Error()))
		return
	}

	reason := req.Reason
	if reason == "" {
		reason = domain.ShadowBanReasonManual
	}

	// Парсим Duration из запроса (например "24h", "30m").
	duration, err := time.ParseDuration(req.Duration)
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid duration format: use Go duration string e.g. '24h', '30m'"))
		return
	}

	if err := h.shadowBan.BanWithDuration(c.Request.Context(), req.Identifier, reason, duration); err != nil {
		RespondError(c, domain.NewInternalError("failed to ban"))
		return
	}
	c.Status(http.StatusCreated)
}

// DeleteShadowBan — DELETE /admin/shadow-bans/:identifier (п.11.2 ТЗ)
func (h *AdminHandler) DeleteShadowBan(c *gin.Context) {
	id := c.Param("identifier")
	if err := h.shadowBan.Unban(c.Request.Context(), id); err != nil {
		RespondError(c, domain.NewInternalError("failed to unban"))
		return
	}
	c.Status(http.StatusOK)
}

// UpdateService — PUT /admin/service (п.11.2 ТЗ).
// Обновляет maintenance mode в реальном времени без перезапуска.
func (h *AdminHandler) UpdateService(c *gin.Context) {
	var req domain.ServiceAdminConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError(err.Error()))
		return
	}
	// Сохраняем в Redis для персистентности.
	if err := h.configStore.SetServiceConfig(c.Request.Context(), req); err != nil {
		RespondError(c, domain.NewInternalError(err.Error()))
		return
	}
	// Обновляем in-memory State — middleware подхватит без перезапуска.
	h.maintState.SetEnabled(req.MaintenanceMode)
	h.maintState.SetMessage(req.MaintenanceMessage)
	c.Status(http.StatusOK)
}
