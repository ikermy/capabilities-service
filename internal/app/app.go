package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"os"

	"github.com/ikermy/capabilities-service/internal/adapters/bff"
	"github.com/ikermy/capabilities-service/internal/adapters/captcha"
	"github.com/ikermy/capabilities-service/internal/adapters/kafka"
	"github.com/ikermy/capabilities-service/internal/adapters/redis"
	"github.com/ikermy/capabilities-service/internal/adapters/storage"
	"github.com/ikermy/capabilities-service/internal/config"
	"github.com/ikermy/capabilities-service/internal/decoder"
	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/ikermy/capabilities-service/internal/maintenance"
	"github.com/ikermy/capabilities-service/internal/ports"
	gintransport "github.com/ikermy/capabilities-service/internal/transport/http/gin"
	"github.com/ikermy/capabilities-service/internal/usecase"
	"github.com/ikermy/capabilities-service/internal/watermark"
	goredis "github.com/redis/go-redis/v9"
)

type Application struct {
	httpServer *gintransport.Server
	clients    []interface{ Close() error }
}

// BuildAPIApp собирает все зависимости Capabilities Verification Service.
func BuildAPIApp(ctx context.Context, cfg config.Config) *Application {
	var app Application

	// 1. Adapter: Redis (п.3.3 ТЗ)
	var rateLimiter ports.RateLimiter
	var hashChecker ports.HashChecker
	var shadowBan ports.ShadowBanManager
	var revisionCache *redis.RevisionCache
	var adminConfigStore ports.AdminConfigStore
	var autoPattern ports.AutoPatternDetector

	if cfg.RedisURL != "" {
		opts, err := goredis.ParseURL(cfg.RedisURL)
		if err != nil {
			log.Fatalf("invalid redis url: %v", err)
		}
		rdb := goredis.NewClient(opts)
		app.clients = append(app.clients, rdb)

		rateLimiter = redis.NewRateLimiter(rdb, cfg.RateLimit)
		hashChecker = redis.NewHashChecker(rdb, cfg.HashCheckTTL)
		shadowBan = redis.NewShadowBanManager(rdb,
			cfg.ShadowBan.RateLimit.Base, cfg.ShadowBan.RateLimit.Jitter,
			cfg.ShadowBan.HashAbuse.Base, cfg.ShadowBan.HashAbuse.Jitter,
			cfg.ShadowBan.AutoPattern.Base, cfg.ShadowBan.AutoPattern.Jitter,
		)
		revisionCache = redis.NewRevisionCache(rdb)
		adminConfigStore = redis.NewAdminConfigStore(rdb)
		autoPattern = redis.NewAutoPatternDetector(rdb)
	} else {
		log.Println("WARN: REDIS_URL not set, using in-memory mock implementations")
		rateLimiter = redis.NewMemoryRateLimiter()
		hashChecker = redis.NewMemoryHashChecker()
		shadowBan = redis.NewMemoryShadowBanManager()
		adminConfigStore = &mockAdminConfigStore{}
		autoPattern = redis.NewMemoryAutoPatternDetector()
	}

	// 2. Adapter: BFF Client (capabilities уточнения ТЗ §1.3)
	var bffClient ports.BffClient
	if cfg.BFFURL != "" {
		bffClient = bff.NewHTTPClient(cfg.BFFURL, cfg.InternalJWT)
	} else {
		log.Println("WARN: BFF_URL not set, using mock BFF client")
		bffClient = bff.NewMockClient()
	}

	// 3. Adapter: Kafka Publisher (п.13.1 ТЗ)
	var eventPublisher ports.EventPublisher
	if cfg.Kafka.Brokers != "" {
		pub := kafka.NewPublisher(cfg.Kafka.Brokers)
		app.clients = append(app.clients, pub)
		eventPublisher = pub
	} else {
		log.Println("WARN: KAFKA_BROKERS not set, using mock publisher")
		eventPublisher = kafka.NewMockPublisher()
	}

	// 4. Ports: Decoder, Watermark, Captcha, Storage (п.3.1 ТЗ)
	pdfDecoder := decoder.New()

	var watermarkApplier ports.WatermarkApplier
	if cfg.Features.EnableWatermark {
		watermarkApplier = watermark.New(cfg.Watermark)
	} else {
		log.Println("WARN: ENABLE_WATERMARK=false, using mock watermark applier")
		watermarkApplier = watermark.NewMockApplier()
	}

	var imageStore ports.ImageStorage
	if cfg.S3.Endpoint != "" {
		s3Client, err := storage.NewS3Storage(cfg.S3)
		if err != nil {
			log.Fatalf("failed to init s3 storage: %v", err)
		}
		imageStore = s3Client
	} else {
		log.Println("WARN: S3_ENDPOINT not set, using mock storage")
		imageStore = storage.NewMockStorage(cfg.S3)
	}

	// hCaptcha верификатор (п.7.2 Layer 1 ТЗ)
	var captchaVerifier ports.CaptchaVerifier
	if cfg.HCaptchaSecret != "" {
		captchaVerifier = captcha.NewHCaptchaVerifier(cfg.HCaptchaSecret)
	} else {
		log.Println("WARN: HCAPTCHA_SECRET not set, using mock captcha verifier")
		captchaVerifier = &mockCaptchaVerifier{}
	}

	// 5. Revision Init (п.6.3 ТЗ)
	revisionStore := initRevisionStore(ctx, bffClient, revisionCache)

	// 6. Maintenance State — динамический флаг обслуживания (п.11.2 ТЗ)
	maintState := maintenance.New(cfg.MaintenanceMode)
	// Восстанавливаем из Redis если сервис перезапустился
	if svcCfg, err := adminConfigStore.GetServiceConfig(ctx); err == nil {
		maintState.SetEnabled(svcCfg.MaintenanceMode)
		maintState.SetMessage(svcCfg.MaintenanceMessage)
	}

	// 7. UseCase
	verifyUC := usecase.NewVerifyUseCase(
		bffClient,
		revisionStore,
		rateLimiter,
		pdfDecoder,
		watermarkApplier,
		imageStore,
		eventPublisher,
		cfg.Features,
	)

	// 8. Transport: Gin HTTP Server
	router := gintransport.SetupRouter(
		cfg,
		verifyUC,
		revisionStore,
		rateLimiter,
		shadowBan,
		hashChecker,
		captchaVerifier,
		eventPublisher,
		adminConfigStore,
		maintState,
		autoPattern,
	)

	app.httpServer = gintransport.NewServer(cfg.Port, router)

	return &app
}

func (a *Application) Run(ctx context.Context) error {
	return a.httpServer.Run(ctx)
}

func (a *Application) Close() {
	for _, c := range a.clients {
		_ = c.Close()
	}
}

// ─── Initialization Helpers ──────────────────────────────────────────────────

// defaultRevisionsFallbackPath — путь к файловому fallback (п.6.1 ТЗ: configs/revisions/).
// Используется как третий уровень: BFF → Redis-кэш → файл.
const defaultRevisionsFallbackPath = "configs/revisions/default.json"

// loadRevisionsFromFile читает ревизии из локального JSON-файла (п.6.1 ТЗ).
func loadRevisionsFromFile(path string) ([]domain.RevisionConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("revision file fallback: read %q: %w", path, err)
	}
	var revisions []domain.RevisionConfig
	if err := json.Unmarshal(data, &revisions); err != nil {
		return nil, fmt.Errorf("revision file fallback: parse %q: %w", path, err)
	}
	return revisions, nil
}

// initRevisionStore получает ревизии от BFF. При фейле падает на Redis-кэш,
// затем на локальный файловый fallback (п.6.1, п.6.3 ТЗ).
// Цепочка: BFF → Redis-кэш → configs/revisions/default.json
func initRevisionStore(ctx context.Context, bff ports.BffClient, cache *redis.RevisionCache) ports.RevisionStore {
	store := &memoryRevisionStore{data: make(map[string]domain.RevisionConfig)}
	logger := slog.Default()

	revisions, err := bff.GetRevisions(ctx)
	if err != nil {
		logger.Warn("Failed to get revisions from BFF, attempting cache fallback",
			"error", err)
		if cache != nil {
			cached, cacheErr := cache.Load(ctx)
			if cacheErr == nil {
				revisions = cached
				logger.Info("Revisions loaded from Redis cache", "count", len(revisions))
			} else {
				logger.Warn("Failed to load revisions from Redis cache, falling back to file",
					"error", cacheErr)
			}
		}
	} else {
		logger.Info("Revisions loaded from BFF", "count", len(revisions))
		// Успешно получили от BFF — сохраняем в кэш асинхронно
		if cache != nil {
			go func() {
				if saveErr := cache.Save(context.Background(), revisions); saveErr != nil {
					logger.Warn("Failed to save revisions to cache", "error", saveErr)
				}
			}()
		}
	}

	// Третий уровень fallback: локальный файл (п.6.1 ТЗ: configs/revisions/).
	// Используется если BFF недоступен И Redis пустой (первый запуск, flush).
	if len(revisions) == 0 {
		fileRevisions, fileErr := loadRevisionsFromFile(defaultRevisionsFallbackPath)
		if fileErr != nil {
			logger.Error("All revision sources failed", "error", fileErr)
		} else {
			logger.Warn("Using built-in file revision fallback",
				"count", len(fileRevisions),
				"path", defaultRevisionsFallbackPath)
			revisions = fileRevisions
		}
	}

	// Фильтруем только Enabled (п.6.3 ТЗ: filterEnabled)
	var enabled []domain.RevisionConfig
	for _, r := range revisions {
		if r.Enabled {
			store.data[r.Name] = r
			enabled = append(enabled, r)
		}
	}
	store.list = enabled

	logger.Info("RevisionStore initialized", "enabled_count", len(enabled), "total", len(revisions))
	return store
}

// Simple in-memory RevisionStore
type memoryRevisionStore struct {
	data map[string]domain.RevisionConfig
	list []domain.RevisionConfig
}

func (m *memoryRevisionStore) Get(_ context.Context, name string) (domain.RevisionConfig, error) {
	if r, ok := m.data[name]; ok {
		return r, nil
	}
	return domain.RevisionConfig{}, fmt.Errorf("revision not found")
}

func (m *memoryRevisionStore) List(_ context.Context) ([]domain.RevisionConfig, error) {
	return m.list, nil
}
func (m *memoryRevisionStore) Set(revisions []domain.RevisionConfig) {
	m.list = revisions
	for _, r := range revisions {
		m.data[r.Name] = r
	}
}

// Mocks
type mockCaptchaVerifier struct{}
func (m *mockCaptchaVerifier) Verify(_ context.Context, _, _ string) error { return nil }

type mockAdminConfigStore struct{}
func (m *mockAdminConfigStore) GetRateLimitConfig(_ context.Context) (domain.RateLimitAdminConfig, error) { return domain.RateLimitAdminConfig{}, nil }
func (m *mockAdminConfigStore) SetRateLimitConfig(_ context.Context, _ domain.RateLimitAdminConfig) error { return nil }
func (m *mockAdminConfigStore) GetServiceConfig(_ context.Context) (domain.ServiceAdminConfig, error) { return domain.ServiceAdminConfig{}, nil }
func (m *mockAdminConfigStore) SetServiceConfig(_ context.Context, _ domain.ServiceAdminConfig) error { return nil }

