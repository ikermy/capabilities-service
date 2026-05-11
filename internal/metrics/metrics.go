package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Метрики сервиса (п.15.1 ТЗ).
// Все метрики регистрируются в DefaultRegisterer при инициализации пакета.
var (
	// RequestsTotal — общее число запросов (п.15.1 ТЗ: capabilities_requests_total).
	RequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "capabilities_requests_total",
		Help: "Total number of verify requests by status and revision.",
	}, []string{"status", "revision"})

	// DecodeDurationMs — время декодирования баркода (п.15.1 ТЗ: capabilities_decode_duration_ms).
	DecodeDurationMs = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "capabilities_decode_duration_ms",
		Help:    "Barcode decode duration in milliseconds (gozxing multi-reader).",
		Buckets: []float64{10, 50, 100, 250, 500, 1000, 2500, 5000},
	})

	// BarcodeGenDurationMs — время вызова BFF /generate-raw (п.15.1 ТЗ: capabilities_barcodegen_duration_ms).
	BarcodeGenDurationMs = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "capabilities_barcodegen_duration_ms",
		Help:    "BFF generate-raw call duration in milliseconds.",
		Buckets: []float64{50, 100, 250, 500, 1000, 2500, 5000, 10000},
	})

	// RateLimitHits — число срабатываний rate limit (п.15.1 ТЗ: capabilities_rate_limit_hits).
	RateLimitHits = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "capabilities_rate_limit_hits",
		Help: "Number of rate limit hits by type (ip, user, session, global).",
	}, []string{"type"})

	// ShadowBansActive — текущее число активных shadow ban (п.15.1 ТЗ: capabilities_shadowbans_active).
	ShadowBansActive = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "capabilities_shadowbans_active",
		Help: "Number of currently active shadow bans.",
	})

	// HashDuplicates — число повторных загрузок одного изображения (п.15.1 ТЗ: capabilities_hash_duplicates).
	HashDuplicates = promauto.NewCounter(prometheus.CounterOpts{
		Name: "capabilities_hash_duplicates",
		Help: "Number of duplicate image hash submissions (repeated uploads of the same image).",
	})
)

