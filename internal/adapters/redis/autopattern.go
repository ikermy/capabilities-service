package redis

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// AutoPatternDetector — детектор паттернов автоматизации для Shadow Ban (п.8.2 ТЗ).
//
// Признаки автоматизации:
//   1. Слишком равномерные интервалы между запросами (< minIntervalMs разброс)
//   2. Аномально высокая частота за короткий период (burst)
//   3. Идентичные User-Agent + IP комбинации с разных сессий
//
// Алгоритм:
//   - Сохраняем временные метки последних N запросов в Redis List (LPUSH + LTRIM)
//   - При каждом запросе анализируем стандартное отклонение интервалов
//   - Если σ < threshold → паттерн автоматизации detected
type AutoPatternDetector struct {
	redis        *goredis.Client
	windowSize   int           // сколько последних запросов анализировать (default: 10)
	windowTTL    time.Duration // TTL окна наблюдения (default: 5 min)
	minStdDevMs  float64       // минимальное σ интервалов в мс (default: 50ms)
	burstLimit   int           // макс запросов за burstWindow (default: 8)
	burstWindow  time.Duration // окно для burst-детекции (default: 10s)
}

// NewAutoPatternDetector создаёт детектор с разумными defaults.
func NewAutoPatternDetector(client *goredis.Client) *AutoPatternDetector {
	return &AutoPatternDetector{
		redis:       client,
		windowSize:  10,
		windowTTL:   5 * time.Minute,
		minStdDevMs: 50.0, // если все запросы приходят с σ < 50ms → бот
		burstLimit:  8,
		burstWindow: 10 * time.Second,
	}
}

// RecordAndDetect записывает запрос от identifier и возвращает true если обнаружен паттерн автоматизации.
// identifier: "ip:{ip}" или "user:{userId}" или "session:{sessionId}".
func (d *AutoPatternDetector) RecordAndDetect(ctx context.Context, identifier string) (bool, error) {
	now := time.Now().UnixMilli()
	tsKey := fmt.Sprintf("autopattern:ts:%s", identifier)
	burstKey := fmt.Sprintf("autopattern:burst:%s", identifier)

	pipe := d.redis.Pipeline()

	// 1. Записываем текущий timestamp в список (sliding window).
	pipe.LPush(ctx, tsKey, now)
	pipe.LTrim(ctx, tsKey, 0, int64(d.windowSize-1))
	pipe.Expire(ctx, tsKey, d.windowTTL)

	// 2. Burst counter — сколько запросов за burstWindow.
	pipe.Incr(ctx, burstKey)
	pipe.Expire(ctx, burstKey, d.burstWindow)

	if _, err := pipe.Exec(ctx); err != nil {
		// Fail open — не блокируем при ошибке Redis.
		return false, nil
	}

	// 3. Проверяем burst.
	burstCount, err := d.redis.Get(ctx, burstKey).Int()
	if err == nil && burstCount > d.burstLimit {
		return true, nil
	}

	// 4. Читаем временные метки.
	rawVals, err := d.redis.LRange(ctx, tsKey, 0, int64(d.windowSize-1)).Result()
	if err != nil || len(rawVals) < d.windowSize {
		// Недостаточно данных для анализа.
		return false, nil
	}

	// 5. Вычисляем интервалы между запросами.
	timestamps := make([]int64, len(rawVals))
	for i, v := range rawVals {
		var ts int64
		if _, err := fmt.Sscan(v, &ts); err != nil {
			return false, nil
		}
		timestamps[i] = ts
	}

	intervals := make([]float64, len(timestamps)-1)
	for i := 0; i < len(timestamps)-1; i++ {
		diff := timestamps[i] - timestamps[i+1] // список в обратном порядке (LPUSH)
		if diff < 0 {
			diff = -diff
		}
		intervals[i] = float64(diff)
	}

	// 6. Считаем среднеквадратическое отклонение интервалов.
	stdDev := stdDeviation(intervals)

	// Если σ < минимального порога — запросы слишком равномерные → бот.
	if stdDev < d.minStdDevMs {
		return true, nil
	}

	return false, nil
}

// stdDeviation вычисляет стандартное отклонение набора значений.
func stdDeviation(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	var sum float64
	for _, v := range vals {
		sum += v
	}
	mean := sum / float64(len(vals))

	var variance float64
	for _, v := range vals {
		diff := v - mean
		variance += diff * diff
	}
	variance /= float64(len(vals))

	// sqrt через итерацию Ньютона (без math.Sqrt чтобы не добавлять зависимость).
	return sqrtNewton(variance)
}

func sqrtNewton(x float64) float64 {
	if x <= 0 {
		return 0
	}
	z := x / 2
	for i := 0; i < 20; i++ {
		z -= (z*z - x) / (2 * z)
	}
	return z
}

// ─── In-Memory mock ──────────────────────────────────────────────────────────

type MemoryAutoPatternDetector struct{}

func NewMemoryAutoPatternDetector() *MemoryAutoPatternDetector {
	return &MemoryAutoPatternDetector{}
}

func (m *MemoryAutoPatternDetector) RecordAndDetect(_ context.Context, _ string) (bool, error) {
	return false, nil
}

