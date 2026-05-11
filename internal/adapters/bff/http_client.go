package bff

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/ikermy/capabilities-service/internal/metrics"
)

const defaultTimeout = 15 * time.Second
const maxRetries = 2
const retryBaseDelay = 100 * time.Millisecond

// HTTPClient — HTTP-клиент для взаимодействия с BFF Service (capabilities уточнения ТЗ §1.2, §1.3).
// Все запросы авторизуются через Service JWT Token (INTERNAL_JWT).
//
// Маршруты BFF (capabilities уточнения ТЗ §4):
//   GET  /internal/revisions                       — список ревизий
//   GET  /internal/revisions/:revision/schema      — схема полей
//   POST /internal/v1/capabilities/generate-raw    — генерация по сырой ANSI-строке
type HTTPClient struct {
	httpClient *http.Client
	baseURL    string
	jwt        string // INTERNAL_JWT — совпадает с INTERNAL_SERVICE_JWT BFF
}

func NewHTTPClient(baseURL, jwt string) *HTTPClient {
	return &HTTPClient{
		httpClient: &http.Client{Timeout: defaultTimeout},
		baseURL:    baseURL,
		jwt:        jwt,
	}
}

// GenerateRaw — POST BFF /internal/v1/capabilities/generate-raw (capabilities уточнения ТЗ §4 п.2-5).
// BFF проксирует запрос в BarcodeGen POST /internal/v1/generate/raw.
// Биллинг не списывается — служебная/демо генерация.
func (c *HTTPClient) GenerateRaw(ctx context.Context, normalizedRaw, format string) (string, error) {
	start := time.Now()
	defer func() {
		metrics.BarcodeGenDurationMs.Observe(float64(time.Since(start).Milliseconds()))
	}()
	reqBody := struct {
		NormalizedRaw string `json:"normalizedRaw"`
		Format        string `json:"format"`
	}{
		NormalizedRaw: normalizedRaw,
		Format:        format,
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("bff: marshal generate-raw request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/internal/v1/capabilities/generate-raw",
		bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("bff: build generate-raw request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.jwt)
	req.Header.Set("X-Service-Name", "capabilities-verification") // п.5.2 ТЗ

	resp, err := c.doWithRetry(req, maxRetries)
	if err != nil {
		return "", fmt.Errorf("bff: generate-raw request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("bff: generate-raw returned %d", resp.StatusCode)
	}

	var result struct {
		ImageUrl string `json:"imageUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("bff: decode generate-raw response: %w", err)
	}
	return result.ImageUrl, nil
}

// GetRevisions — GET BFF /internal/revisions (capabilities уточнения ТЗ §1.2).
// BarcodeGen больше не управляет ревизиями — они переехали в YAML конфиги внутри BFF.
func (c *HTTPClient) GetRevisions(ctx context.Context) ([]domain.RevisionConfig, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/internal/revisions", nil)
	if err != nil {
		return nil, fmt.Errorf("bff: build get-revisions request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.jwt)
	req.Header.Set("X-Service-Name", "capabilities-verification") // п.5.2 ТЗ

	resp, err := c.doWithRetry(req, maxRetries)
	if err != nil {
		return nil, fmt.Errorf("bff: get-revisions request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bff: get-revisions returned %d", resp.StatusCode)
	}

	var result struct {
		Revisions []domain.RevisionConfig `json:"revisions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("bff: decode revisions response: %w", err)
	}
	return result.Revisions, nil
}

// GetRevisionSchema — GET BFF /internal/revisions/:revision/schema (capabilities уточнения ТЗ §1.2).
// Детальная схема полей для AAMVA-маппинга при декодировании Raw Text.
func (c *HTTPClient) GetRevisionSchema(ctx context.Context, revision string) ([]domain.FieldConfig, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/internal/revisions/"+revision+"/schema", nil)
	if err != nil {
		return nil, fmt.Errorf("bff: build get-revision-schema request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.jwt)
	req.Header.Set("X-Service-Name", "capabilities-verification") // п.5.2 ТЗ

	resp, err := c.doWithRetry(req, maxRetries)
	if err != nil {
		return nil, fmt.Errorf("bff: get-revision-schema request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bff: get-revision-schema returned %d", resp.StatusCode)
	}

	var result struct {
		Fields []domain.FieldConfig `json:"fields"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("bff: decode revision schema response: %w", err)
	}
	return result.Fields, nil
}

// doWithRetry выполняет HTTP-запрос с повторными попытками при сетевых ошибках и 5xx ответах (п.5.2 ТЗ).
// Использует экспоненциальный backoff: 100ms, 200ms.
func (c *HTTPClient) doWithRetry(req *http.Request, maxAttempts int) (*http.Response, error) {
	var lastErr error
	delay := retryBaseDelay

	for attempt := 0; attempt <= maxAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-req.Context().Done():
				return nil, req.Context().Err()
			case <-time.After(delay):
				delay *= 2
			}
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			// Только сетевые ошибки — повторяем.
			continue
		}

		// 5xx — повторяем; остальное возвращаем как есть.
		if resp.StatusCode >= 500 {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("server error: %d", resp.StatusCode)
			continue
		}

		return resp, nil
	}

	return nil, fmt.Errorf("all %d attempts failed, last error: %w", maxAttempts+1, lastErr)
}

