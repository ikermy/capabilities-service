# Capabilities Verification Service

Демонстрационный микросервис платформы **barcode.site**, позволяющий потенциальным клиентам убедиться в возможностях платформы по работе с PDF417-баркодами.

> **Ключевой принцип:** сервис является **оркестратором**, а не генератором. Он декодирует входное изображение, нормализует Raw Text и делегирует генерацию внешнему BFF-сервису. Сам баркоды не создаёт.

---

## Содержание

- [Возможности](#возможности)
- [Архитектура](#архитектура)
- [Стек](#стек)
- [API](#api)
- [Конфигурация](#конфигурация)
- [Feature Flags](#feature-flags)
- [Anti-Abuse защита](#anti-abuse-защита)
- [Запуск](#запуск)
- [Сборка с CGO (ZXing)](#сборка-с-cgo-zxing)
- [Мониторинг](#мониторинг)

---

## Возможности

| Функция | Описание |
|---|---|
| **Декодирование** | PDF417 через ZXing-cpp (CGO bridge) |
| **Валидация** | Проверка ANSI/AAMVA структуры и ревизии |
| **Перегенерация** | Делегирование BFF → BarcodeGen для 1:1-воссоздания |
| **Watermark** | Диагональная надпись `DEMO - barcode.site` на результате |
| **Rate Limiting** | По IP / userId / sessionId + глобальный лимит (Redis) |
| **Shadow Ban** | Скрытая блокировка нарушителей с нечётким временем бана |
| **Hash Check** | Запрет повторной обработки одного изображения |
| **hCaptcha** | Защита от ботов на входе |
| **Admin API** | Управление лимитами и банами в реальном времени |

---

## Архитектура

```
POST /api/v1/verify
        │
        ▼
┌─────────────────────────────────────────┐
│  Middleware pipeline                    │
│  1. MaintenanceMode                     │
│  2. CaptchaMiddleware   (hCaptcha)      │
│  3. CheckAuthMiddleware (JWT optional)  │
│  4. RateLimit + ShadowBan               │
│  5. HashCheck                           │
└───────────────┬─────────────────────────┘
                │
                ▼
        VerifyUseCase
                │
      ┌─────────┴─────────┐
      ▼                   ▼
  Decoder            RevisionStore
  (ZXing-cpp)        (BFF / cache)
      │
      ▼
  BFF Client ──► POST /internal/generate
      │
      ▼
  WatermarkApplier
      │
      ▼
  S3 Upload ──► Return {imageUrl}
```

### Структура проекта

```
capabilities-service/
├── cmd/server/main.go          # Точка входа
├── internal/
│   ├── adapters/
│   │   ├── bff/                # HTTP-клиент к BFF
│   │   ├── captcha/            # hCaptcha верификация
│   │   ├── kafka/              # Публикация событий
│   │   ├── redis/              # Rate limit, hash check, shadow ban
│   │   └── storage/            # S3 для watermarked изображений
│   ├── config/                 # ENV-конфигурация
│   ├── decoder/                # ZXing-cpp CGO wrapper + AAMVA парсер
│   ├── domain/                 # Доменные типы и ошибки
│   ├── maintenance/            # Maintenance mode state
│   ├── metrics/                # Prometheus метрики
│   ├── ports/                  # Интерфейсы (DI)
│   ├── transport/http/gin/     # HTTP роутер, хендлеры, middleware
│   ├── usecase/                # Основной бизнес-флоу
│   └── watermark/              # Наложение watermark
├── configs/revisions/          # Локальный fallback кэш ревизий
├── Dockerfile                  # Multi-stage: ZXing → Go binary → runtime
└── docker-compose.yml
```

---

## Стек

| Компонент | Технология                                 |
|---|--------------------------------------------|
| Runtime | Go 1.25                                    |
| HTTP Framework | Gin                                        |
| Декодер баркодов | ZXing-cpp v2.2.1 (CGO)                     |
| Обработка изображений | disintegration/imaging, golang.org/x/image |
| Rate Limit / Shadow Ban | Redis (go-redis/v9)                        |
| Хранение результатов | S3-совместимое (MinIO / AWS)               |
| События | Kafka (segmentio/kafka-go)                 |
| Метрики | Prometheus (client_golang)                 |
| Watermark | golang/freetype                            |

---

## API

### `POST /api/v1/verify`

Загрузить изображение баркода и получить декодированные данные + перегенерированный демо-баркод.

**Request** (`multipart/form-data`):

| Поле | Тип | Обязательно | Описание |
|---|---|---|---|
| `image` | binary | ✅ | PNG / JPEG / WebP, макс. 10 MB, макс. 4096×4096 |
| `captcha` | string | ✅ | hCaptcha response token |
| `userId` | string | ➖ | Для userID-лимитов |
| `sessionId` | string | ➖ | Для session-лимитов |

**Headers:**
```
Content-Type:  multipart/form-data
X-Session-ID:  <session-id>
Authorization: Bearer <jwt>   (опционально)
```

**Response 200:**
```json
{
  "success": true,
  "decoded": {
    "rawData": "ANSI636026080102DL...",
    "format": "PDF417",
    "revision": "US_CA_08292017",
    "fields": {
      "firstName": "JOHN",
      "lastName": "DOE",
      "dateOfBirth": "1990-01-15",
      "documentNumber": "D1234567"
    }
  },
  "regenerated": {
    "imageUrl": "https://cdn.example.com/demo/abc123.png",
    "watermarked": true,
    "expiresAt": "2026-01-05T15:00:00Z"
  },
  "limits": {
    "remaining": 3,
    "resetsAt": "2026-01-05T14:05:00Z"
  }
}
```

**Коды ошибок:**

| HTTP | Code | Описание |
|---|---|---|
| 400 | `INVALID_IMAGE` | Невалидное изображение |
| 400 | `DECODE_FAILED` | Не удалось декодировать баркод |
| 400 | `UNSUPPORTED_REVISION` | Неподдерживаемая ревизия |
| 400 | `CAPTCHA_FAILED` | Невалидный captcha token |
| 429 | `RATE_LIMIT_EXCEEDED` | Превышен лимит запросов |
| 503 | `SERVICE_UNAVAILABLE` | BFF недоступен |

---

### `GET /api/v1/revisions`

Получить список поддерживаемых AAMVA-ревизий.

```json
{
  "revisions": [
    {
      "name": "US_CA_08292017",
      "displayName": "California Driver License (2017)",
      "state": "CA",
      "country": "US"
    }
  ]
}
```

---

### Admin API (`/admin/*`)

Требует заголовок `Authorization: Bearer <ADMIN_JWT>`.

| Метод | Путь | Описание |
|---|---|---|
| `GET` | `/admin/config` | Текущая конфигурация |
| `PUT` | `/admin/config/rate-limit` | Обновить rate limits |
| `GET` | `/admin/shadow-bans` | Список активных банов |
| `POST` | `/admin/shadow-bans` | Добавить ручной бан |
| `DELETE` | `/admin/shadow-bans/:identifier` | Снять бан |
| `PUT` | `/admin/service` | Включить/выключить сервис |

---

### Observability

| Путь | Описание |
|---|---|
| `GET /health` | Liveness probe |
| `GET /metrics` | Prometheus metrics |

---

## Конфигурация

Все параметры задаются переменными окружения:

```env
# Server
PORT=8080
ENV=production

# BFF (источник ревизий и генерации)
BFF_URL=http://bff:8080
INTERNAL_JWT=<shared-secret>

# Admin
ADMIN_JWT=<admin-token>

# Redis
REDIS_URL=redis://redis:6379/0

# hCaptcha
HCAPTCHA_SECRET=<secret>

# Rate Limits (запросов в период)
RATE_LIMIT_IP_PER_MINUTE=5
RATE_LIMIT_IP_PER_HOUR=20
RATE_LIMIT_USER_PER_MINUTE=10
RATE_LIMIT_USER_PER_HOUR=50
RATE_LIMIT_SESSION_PER_MINUTE=5
RATE_LIMIT_GLOBAL_PER_MINUTE=100

# Shadow Ban (Go duration: 30m, 1h, ...)
SHADOWBAN_RATE_LIMIT_BASE=30m
SHADOWBAN_RATE_LIMIT_JITTER=10m
SHADOWBAN_HASH_ABUSE_BASE=1h
SHADOWBAN_HASH_ABUSE_JITTER=20m
SHADOWBAN_AUTO_PATTERN_BASE=2h
SHADOWBAN_AUTO_PATTERN_JITTER=30m

# Watermark
WATERMARK_TEXT="DEMO - barcode.site"
WATERMARK_ENABLED=true

# Hash Check
HASH_CHECK_TTL=1h

# S3
S3_ENDPOINT=https://s3.amazonaws.com
S3_REGION=us-east-1
S3_BUCKET=barcodes-demo
S3_ACCESS_KEY=<key>
S3_SECRET_KEY=<secret>
S3_PUBLIC_URL=https://cdn.example.com/demo

# Kafka
KAFKA_BROKERS=kafka:9092
KAFKA_GROUP_ID=capabilities-service
```

---

## Feature Flags

Все флаги управляют включением функций без перезапуска через ENV или `PUT /admin/service`.

| Флаг | Default | Описание |
|---|---|---|
| `ENABLE_SHADOW_BAN` | `true` | Shadow ban |
| `ENABLE_HASH_CHECK` | `true` | Проверка повторных изображений |
| `ENABLE_CAPTCHA` | `true` | hCaptcha |
| `ENABLE_WATERMARK` | `true` | Watermark на результатах |
| `ENABLE_USER_LIMITS` | `true` | Rate limits по userId |
| `MAINTENANCE_MODE` | `false` | Режим обслуживания (503 на все запросы) |

**Рекомендуемый порядок первого деплоя:**
1. `ENABLE_SHADOW_BAN=false` → деплой → мониторинг 1 ч
2. `ENABLE_SHADOW_BAN=true` → мониторинг 24 ч

---

## Anti-Abuse защита

```
Layer 1  hCaptcha          — отсеивает ботов до обработки
Layer 2  Rate Limiting     — IP / userId / session / global (Redis)
Layer 3  Hash Check        — запрет повторной обработки одного изображения (SHA-256, TTL 1h)
Layer 4  Shadow Ban        — скрытая блокировка с нечётким временем (jitter)
Layer 5  Global Limits     — защита инфраструктуры
```

### Shadow Ban — критерии

| Триггер | Порог | Длительность |
|---|---|---|
| Превышение rate limit | 5 раз / час | 30 мин ± 10 мин |
| Повторный hash | 10 раз | 1 час ± 20 мин |
| Паттерн автоматизации | detected | 2 часа ± 30 мин |
| Ручной бан (admin) | — | configurable |

Забаненный пользователь получает случайную правдоподобную ошибку (503 / 500 / 422 / 408) с задержкой 3–8 секунд — не знает, что заблокирован.

---

## Запуск

### Docker Compose (рекомендуется)

```bash
docker compose up --build
```

Сервис доступен на `http://localhost:8081`.

> В `docker-compose.yml` captcha, watermark, shadow ban и hash check **отключены** по умолчанию для локальной разработки.

### Production

```bash
docker build -t capabilities-service .
docker run -p 8080:8080 --env-file .env capabilities-service
```

---

## Сборка с CGO (ZXing)

Декодер использует **ZXing-cpp** через CGO. Собрать бинарь вне Docker **без** установленной ZXing-cpp нельзя.

Dockerfile содержит три стадии:

| Stage | Образ | Действие |
|---|---|---|
| `zxing-builder` | `debian:bookworm-slim` | Сборка ZXing-cpp v2.2.1 из исходников |
| `go-builder` | `golang:1.24-bookworm` | `CGO_ENABLED=1 go build` с линковкой `-lZXing` |
| `runtime` | `debian:bookworm-slim` | Только `libZXing.so` + бинарь |

Для локальной сборки без CGO используется build-тег `!cgo` — в этом случае декодер возвращает заглушку.

---

## Мониторинг

- **Prometheus** метрики на `/metrics`
- Конфиги для **Grafana / Loki / Promtail** находятся в `monitoring/`
- Алерты: `monitoring/alerts.yml`

### Redis-структуры

```
ratelimit:{type}:{identifier}   — счётчики (TTL = window)
shadowban:{identifier}          — JSON {reason, bannedAt, expiresAt}
hash:{userId}:{sha256}          — "1" (TTL = HASH_CHECK_TTL)
revisions:list                  — JSON массив ревизий (TTL = 24h)
config:ratelimit                — JSON конфиг лимитов
```

---

## Rollback

| Критерий | Порог | Действие |
|---|---|---|
| Error rate | > 20% за 5 мин | Rollback |
| BFF errors | > 50% | Rollback |
| Latency p99 | > 10s | Расследование |

```bash
# 1. Включить maintenance mode
kubectl set env deployment/capabilities-service MAINTENANCE_MODE=true

# 2. Откатить
kubectl rollout undo deployment/capabilities-service

# 3. Выключить maintenance mode
kubectl set env deployment/capabilities-service MAINTENANCE_MODE=false
```

