package gin

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/ikermy/capabilities-service/internal/decoder"
	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/ikermy/capabilities-service/internal/ports"
	"github.com/ikermy/capabilities-service/internal/usecase"
	_ "golang.org/x/image/webp"
)

const maxImageResolution = 4096 // п.12.2 ТЗ: 4096x4096

// allowedImageFormats — допустимые форматы по п.12.2 ТЗ.
var allowedImageFormats = map[string]bool{
	"png":  true,
	"jpeg": true,
	"webp": true,
}

// validateImageFormat проверяет допустимый формат и максимальное разрешение (п.12.2 ТЗ).
// validateImageFormat проверяет допустимый формат и максимальное разрешение (п.12.2 ТЗ).
func validateImageFormat(data []byte) error {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return domain.NewInvalidImageError("unable to detect image format")
	}
	if !allowedImageFormats[format] {
		return domain.NewInvalidImageError("unsupported image format: only PNG, JPEG, WebP are allowed")
	}
	if cfg.Width > maxImageResolution || cfg.Height > maxImageResolution {
		return domain.NewInvalidImageError("image resolution exceeds maximum 4096x4096")
	}
	return nil
}

type VerifyHandler struct {
	uc            *usecase.VerifyUseCase
	revisionStore ports.RevisionStore
}

func NewVerifyHandler(uc *usecase.VerifyUseCase, revStore ports.RevisionStore) *VerifyHandler {
	return &VerifyHandler{uc: uc, revisionStore: revStore}
}

// Verify — POST /api/v1/verify (п.10.1 ТЗ).
func (h *VerifyHandler) Verify(c *gin.Context) {
	// Валидация размера до загрузки в память (п.5.6 ТЗ).
	if c.Request.ContentLength > decoder.MaxImageSize {
		RespondError(c, domain.NewPayloadTooLargeError())
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, decoder.MaxImageSize)

	// Читаем imageData: приоритет — context (проставлен HashCheckMiddleware),
	// fallback — прямое чтение из формы (если middleware не в цепочке, напр. в тестах).
	var imageData []byte
	if raw, exists := c.Get("imageData"); exists {
		imageData = raw.([]byte)
	} else {
		file, _, err := c.Request.FormFile("image")
		if err != nil {
			RespondError(c, domain.NewInvalidImageError("missing or invalid 'image' form field"))
			return
		}
		defer func() { _ = file.Close() }()
		imageData, err = io.ReadAll(file)
		if err != nil {
			RespondError(c, domain.NewInvalidImageError("failed to read image data"))
			return
		}
	}

	// П.12.2 ТЗ: проверка формата и разрешения изображения
	if err := validateImageFormat(imageData); err != nil {
		RespondError(c, err)
		return
	}

	req := domain.VerifyRequest{
		ImageData:    imageData,
		CaptchaToken: c.PostForm("captcha"),
		SessionID:    c.PostForm("sessionId"),
		IP:           c.ClientIP(),
	}

	if sessionHeader := c.GetHeader("X-Session-ID"); sessionHeader != "" {
		req.SessionID = sessionHeader
	}

	req.UserID = c.PostForm("userId")
	if jwtUser, exists := c.Get("userID"); exists && req.UserID == "" {
		req.UserID = jwtUser.(string)
	}

	resp, err := h.uc.Execute(c.Request.Context(), req)
	if err != nil {
		RespondError(c, err)
		return
	}

	// Обновляем Limits из middleware (могли измениться)
	if limitsRaw, exists := c.Get("limits"); exists {
		if limits, ok := limitsRaw.(*domain.LimitsInfo); ok {
			resp.Limits = limits
		}
	}

	c.JSON(http.StatusOK, resp)
}

// GetRevisions — GET /api/v1/revisions (п.10.2 ТЗ).
func (h *VerifyHandler) GetRevisions(c *gin.Context) {
	revisions, err := h.revisionStore.List(c.Request.Context())
	if err != nil {
		RespondError(c, domain.NewInternalError("failed to get revisions"))
		return
	}

	var items []domain.RevisionListItem
	for _, r := range revisions {
		items = append(items, domain.RevisionListItem{
			Name:        r.Name,
			DisplayName: r.DisplayName,
			State:       r.State,
			Country:     r.Country,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"revisions": items,
	})
}
