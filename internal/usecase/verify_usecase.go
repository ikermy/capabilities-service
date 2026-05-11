package usecase

import (
	"context"
	"fmt"
	"time"

	"github.com/ikermy/capabilities-service/internal/config"
	"github.com/ikermy/capabilities-service/internal/decoder"
	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/ikermy/capabilities-service/internal/metrics"
	"github.com/ikermy/capabilities-service/internal/ports"
)

// VerifyUseCase — основной процесс демонстрации/валидации (п.4 ТЗ).
// Hash check и shadow ban вынесены в HashCheckMiddleware (п.4.1 ТЗ — Layer 3).
type VerifyUseCase struct {
	bffClient     ports.BffClient
	revisionStore ports.RevisionStore
	rateLimiter   ports.RateLimiter
	decoder       ports.PDF417Decoder
	watermark     ports.WatermarkApplier
	storage       ports.ImageStorage
	events        ports.EventPublisher
	features      config.FeatureFlags
}

func NewVerifyUseCase(
	bffClient ports.BffClient,
	revisionStore ports.RevisionStore,
	rateLimiter ports.RateLimiter,
	decoder ports.PDF417Decoder,
	watermark ports.WatermarkApplier,
	storage ports.ImageStorage,
	events ports.EventPublisher,
	features config.FeatureFlags,
) *VerifyUseCase {
	return &VerifyUseCase{
		bffClient:     bffClient,
		revisionStore: revisionStore,
		rateLimiter:   rateLimiter,
		decoder:       decoder,
		watermark:     watermark,
		storage:       storage,
		events:        events,
		features:      features,
	}
}

// Execute выполняет пайплайн Capabilities Verification (п.4.1 ТЗ).
// Предусловие: hash check уже выполнен в HashCheckMiddleware до вызова этого метода.
func (uc *VerifyUseCase) Execute(ctx context.Context, req domain.VerifyRequest) (*domain.VerifyResponse, error) {
	startTime := time.Now()

	// 1. Publish VerifyStarted (п.13.1 ТЗ)
	if err := uc.events.PublishVerifyStarted(ctx, domain.VerifyStartedEvent{
		SessionID: req.SessionID,
		IP:        req.IP,
	}); err != nil {
		return nil, fmt.Errorf("failed to publish verify started event: %w", err)
	}

	// Defer: recover panic → publish failed event
	var activeRevision string
	defer func() {
		if rec := recover(); rec != nil {
			_ = uc.events.PublishVerifyFailed(ctx, domain.VerifyFailedEvent{Reason: "panic"})
			panic(rec)
		}
	}()

	// 2. Rate Limit (п.7.2 ТЗ) — дополнительная проверка на уровне usecase.
	limits, err := uc.rateLimiter.Check(ctx, req.IP, req.UserID, req.SessionID)
	if err != nil {
		evtErr := uc.events.PublishVerifyFailed(ctx, domain.VerifyFailedEvent{Reason: "rate_limit"})
		if evtErr != nil {
			err = fmt.Errorf("%w (also failed to publish event: %v)", err, evtErr)
		}
		metrics.RequestsTotal.WithLabelValues("rate_limit_exceeded", "").Inc()
		return nil, err
	}

	// 3. Decode PDF417 (п.4.1 ТЗ)
	decodeStart := time.Now()
	decoded, err := uc.decoder.Decode(ctx, req.ImageData)
	metrics.DecodeDurationMs.Observe(float64(time.Since(decodeStart).Milliseconds()))
	if err != nil {
		evtErr := uc.events.PublishVerifyFailed(ctx, domain.VerifyFailedEvent{Reason: "decode_failed"})
		decodeErr := domain.NewDecodeFailedError(err)
		metrics.RequestsTotal.WithLabelValues("decode_failed", "").Inc()
		if evtErr != nil {
			return nil, fmt.Errorf("%w (also failed to publish event: %v)", decodeErr, evtErr)
		}
		return nil, decodeErr
	}

	// 4. Validate Raw Text (п.5.5 ТЗ: garbage check)
	if err := decoder.ValidateRawText(decoded.RawData); err != nil {
		evtErr := uc.events.PublishVerifyFailed(ctx, domain.VerifyFailedEvent{Reason: "garbage_data"})
		metrics.RequestsTotal.WithLabelValues("garbage_data", "").Inc()
		if evtErr != nil {
			err = fmt.Errorf("%w (also failed to publish event: %v)", err, evtErr)
		}
		return nil, err
	}

	// 5. Normalize Raw Text (п.5.3 ТЗ)
	normalizedRaw, err := decoder.NormalizeRawText(decoded.RawData)
	if err != nil {
		evtErr := uc.events.PublishVerifyFailed(ctx, domain.VerifyFailedEvent{Reason: "normalize_failed"})
		if evtErr != nil {
			err = fmt.Errorf("%w (also failed to publish event: %v)", err, evtErr)
		}
		return nil, err
	}

	// 6. Получить конфигурацию ревизии (п.6 ТЗ)
	allRevisions, _ := uc.revisionStore.List(ctx)
	activeRevision = decoder.DetectRevision(normalizedRaw, allRevisions)
	if activeRevision == "" && len(allRevisions) > 0 {
		activeRevision = allRevisions[0].Name
	}
	decoded.Revision = activeRevision

	revConfig, err := uc.revisionStore.Get(ctx, activeRevision)
	if err != nil {
		evtErr := uc.events.PublishVerifyFailed(ctx, domain.VerifyFailedEvent{Reason: "unsupported_revision"})
		unsupportedErr := domain.NewUnsupportedRevisionError(activeRevision)
		metrics.RequestsTotal.WithLabelValues("unsupported_revision", activeRevision).Inc()
		if evtErr != nil {
			return nil, fmt.Errorf("%w (also failed to publish event: %v)", unsupportedErr, evtErr)
		}
		return nil, unsupportedErr
	}

	decoded.Fields = decoder.ParseFields(normalizedRaw, revConfig.Fields)

	// 7. Сгенерировать новый баркод через BFF (capabilities уточнения ТЗ §4 п.5)
	bffStart := time.Now()
	imageUrl, err := uc.bffClient.GenerateRaw(ctx, normalizedRaw, "pdf417")
	metrics.BarcodeGenDurationMs.Observe(float64(time.Since(bffStart).Milliseconds()))
	if err != nil {
		evtErr := uc.events.PublishVerifyFailed(ctx, domain.VerifyFailedEvent{Reason: "barcodegen"})
		svcErr := domain.NewServiceUnavailableError(fmt.Errorf("failed to generate barcode: %w", err))
		metrics.RequestsTotal.WithLabelValues("barcodegen_failed", "").Inc()
		if evtErr != nil {
			return nil, fmt.Errorf("%w (also failed to publish event: %v)", svcErr, evtErr)
		}
		return nil, svcErr
	}

	// 8. Watermarking (п.9 ТЗ)
	finalImageUrl := imageUrl
	watermarkedFlag := false

	if uc.features.EnableWatermark {
		watermarkedBytes, err := uc.watermark.ApplyToURL(ctx, imageUrl)
		if err != nil {
			evtErr := uc.events.PublishVerifyFailed(ctx, domain.VerifyFailedEvent{Reason: "watermark"})
			internalErr := domain.NewInternalError("failed to apply watermark")
			if evtErr != nil {
				return nil, fmt.Errorf("%w (also failed to publish event: %v)", internalErr, evtErr)
			}
			return nil, internalErr
		}

		uniqueImageName := fmt.Sprintf("demo-%d-%s.png", time.Now().UnixNano(), req.SessionID)
		if req.SessionID == "" {
			uniqueImageName = fmt.Sprintf("demo-%d.png", time.Now().UnixNano())
		}
		uploadedURL, err := uc.storage.Upload(ctx, uniqueImageName, watermarkedBytes, "image/png")
		if err != nil {
			evtErr := uc.events.PublishVerifyFailed(ctx, domain.VerifyFailedEvent{Reason: "storage_upload"})
			internalErr := domain.NewInternalError("failed to save final image")
			if evtErr != nil {
				return nil, fmt.Errorf("%w (also failed to publish event: %v)", internalErr, evtErr)
			}
			return nil, internalErr
		}

		finalImageUrl = uploadedURL
		watermarkedFlag = true
	}

	// 9. Собрать ответ
	if err := uc.events.PublishVerifyCompleted(ctx, domain.VerifyCompletedEvent{
		Revision: activeRevision,
		Duration: time.Since(startTime),
	}); err != nil {
		return nil, fmt.Errorf("failed to publish verify completed event: %w", err)
	}

	metrics.RequestsTotal.WithLabelValues("success", activeRevision).Inc()

	return &domain.VerifyResponse{
		Success: true,
		Decoded: decoded,
		Regenerated: &domain.RegeneratedBarcode{
			ImageURL:    finalImageUrl,
			Watermarked: watermarkedFlag,
			ExpiresAt:   time.Now().Add(24 * time.Hour),
		},
		Limits: limits,
	}, nil
}
