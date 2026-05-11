package gin

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/ikermy/capabilities-service/internal/domain"
)

// ErrorResponse — тело JSON-ответа при ошибке.
type ErrorResponse struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// RespondError — централизованный маппинг AppError → HTTP ответ (п.10.1 ТЗ).
func RespondError(c *gin.Context, err error) {
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		c.JSON(appErr.HTTPStatus, ErrorResponse{
			Code:    appErr.Code,
			Message: appErr.Message,
			Details: appErr.Details,
		})
		return
	}
	c.JSON(http.StatusInternalServerError, ErrorResponse{
		Code:    domain.ErrCodeInternalError,
		Message: err.Error(),
	})
}

