package domain

import "fmt"

// Коды ошибок по п.10.1 ТЗ.
const (
	ErrCodeInvalidImage        = "INVALID_IMAGE"        // 400
	ErrCodeDecodeFailed        = "DECODE_FAILED"        // 400
	ErrCodeUnsupportedRevision = "UNSUPPORTED_REVISION" // 400
	ErrCodeCaptchaFailed       = "CAPTCHA_FAILED"       // 400
	ErrCodeGarbageData         = "GARBAGE_DATA"         // 400
	ErrCodePayloadTooLarge     = "PAYLOAD_TOO_LARGE"    // 413
	ErrCodeRateLimitExceeded   = "RATE_LIMIT_EXCEEDED"  // 429
	ErrCodeAlreadyProcessed    = "ALREADY_PROCESSED"    // 429
	ErrCodeServiceUnavailable  = "SERVICE_UNAVAILABLE"  // 503
	ErrCodeValidation          = "VALIDATION_ERROR"     // 400
	ErrCodeInternalError       = "INTERNAL_ERROR"       // 500
)

// AppError — структурированная ошибка сервиса (п.10.1 ТЗ).
// Реализует интерфейс error. Хендлер извлекает HTTPStatus через errors.As.
type AppError struct {
	Code       string         `json:"code"`
	HTTPStatus int            `json:"-"`
	Message    string         `json:"message"`
	Details    map[string]any `json:"details,omitempty"`
}

func (e *AppError) Error() string {
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

// Конструкторы — по одному на каждый код ошибки из п.10.1 ТЗ.

func NewInvalidImageError(msg string) *AppError {
	return &AppError{Code: ErrCodeInvalidImage, HTTPStatus: 400, Message: msg}
}

func NewDecodeFailedError(cause error) *AppError {
	return &AppError{Code: ErrCodeDecodeFailed, HTTPStatus: 400, Message: cause.Error()}
}

func NewUnsupportedRevisionError(revision string) *AppError {
	return &AppError{
		Code:       ErrCodeUnsupportedRevision,
		HTTPStatus: 400,
		Message:    fmt.Sprintf("revision %q is not supported for demo", revision),
	}
}

func NewCaptchaFailedError() *AppError {
	return &AppError{Code: ErrCodeCaptchaFailed, HTTPStatus: 400, Message: "captcha verification failed"}
}

func NewGarbageDataError() *AppError {
	return &AppError{Code: ErrCodeGarbageData, HTTPStatus: 400, Message: "decoded data does not appear to be a valid AAMVA barcode"}
}

func NewPayloadTooLargeError() *AppError {
	return &AppError{Code: ErrCodePayloadTooLarge, HTTPStatus: 413, Message: "image exceeds maximum allowed size of 10MB"}
}

func NewRateLimitExceededError(resetsAt string, remaining int) *AppError {
	return &AppError{
		Code:       ErrCodeRateLimitExceeded,
		HTTPStatus: 429,
		Message:    "rate limit exceeded",
		Details:    map[string]any{"resetsAt": resetsAt, "remaining": remaining},
	}
}

func NewAlreadyProcessedError() *AppError {
	return &AppError{Code: ErrCodeAlreadyProcessed, HTTPStatus: 429, Message: "this image was already processed recently"}
}

func NewServiceUnavailableError(cause error) *AppError {
	return &AppError{Code: ErrCodeServiceUnavailable, HTTPStatus: 503, Message: cause.Error()}
}

func NewInternalError(msg string) *AppError {
	return &AppError{Code: ErrCodeInternalError, HTTPStatus: 500, Message: msg}
}

func NewValidationError(msg string) *AppError {
	return &AppError{Code: ErrCodeValidation, HTTPStatus: 400, Message: msg}
}



