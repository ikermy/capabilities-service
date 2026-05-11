package captcha

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ikermy/capabilities-service/internal/domain"
)

const hCaptchaVerifyURL = "https://hcaptcha.com/siteverify"

// HCaptchaVerifier — реализация CaptchaVerifier для hCaptcha (п.7.2 Layer 1 ТЗ).
type HCaptchaVerifier struct {
	secret     string
	httpClient *http.Client
}

// NewHCaptchaVerifier создаёт новый hCaptcha верификатор.
func NewHCaptchaVerifier(secret string) *HCaptchaVerifier {
	return &HCaptchaVerifier{
		secret:     secret,
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
}

type hCaptchaResponse struct {
	Success     bool     `json:"success"`
	ErrorCodes  []string `json:"error-codes"`
	ChallengeTS string   `json:"challenge_ts"`
	Hostname    string   `json:"hostname"`
}

// Verify проверяет hCaptcha token у hcaptcha.com/siteverify (п.7.2 ТЗ).
// Возвращает domain.NewCaptchaFailedError() при невалидном токене.
func (v *HCaptchaVerifier) Verify(ctx context.Context, token, remoteIP string) error {
	formData := url.Values{
		"secret":   {v.secret},
		"response": {token},
	}
	if remoteIP != "" {
		formData.Set("remoteip", remoteIP)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hCaptchaVerifyURL,
		strings.NewReader(formData.Encode()))
	if err != nil {
		return fmt.Errorf("hcaptcha: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := v.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("hcaptcha: request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result hCaptchaResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("hcaptcha: decode response: %w", err)
	}

	if !result.Success {
		return domain.NewCaptchaFailedError()
	}
	return nil
}

