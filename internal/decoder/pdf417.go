package decoder

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"time"
	"unicode"

	"github.com/ikermy/capabilities-service/internal/domain"
	"github.com/ikermy/capabilities-service/internal/metrics"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/aztec"
	"github.com/makiuchi-d/gozxing/datamatrix"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/makiuchi-d/gozxing/qrcode"
	_ "golang.org/x/image/webp" // WebP поддержка (п.12.2 ТЗ)
)

// MaxImageSize — максимальный размер изображения 10MB (п.12.2 ТЗ).
const MaxImageSize = 10 * 1024 * 1024

// MaxImageWidth и MaxImageHeight — максимальное разрешение (п.12.2 ТЗ).
const MaxImageWidth = 4096
const MaxImageHeight = 4096

// PDF417Decoder — декодер PDF417 баркодов (п.3.1, п.4.1 ТЗ).
//
// Реализация: github.com/makiuchi-d/gozxing — pure-Go порт ZXing.
//
// Статус поддержки форматов (gozxing v0.1.1):
//   - QR Code       ✓ поддерживается
//   - DataMatrix    ✓ поддерживается
//   - Code128       ✓ поддерживается
//   - Code39/93     ✓ поддерживается
//   - EAN-8/13      ✓ поддерживается
//   - Aztec         ✓ поддерживается
//   - PDF417        ✗ не реализован в gozxing (reader отсутствует)
//
// PDF417 — основной формат AAMVA водительских удостоверений США/Канады (п.3.1 ТЗ).
// До появления официального PDF417-ридера в gozxing декодирование выполняется через
// попытку всех доступных форматов. Для реализации PDF417 в будущем достаточно добавить
// pdf417.NewPDF417Reader() в список readers в decodeWithZxing.
type PDF417Decoder struct{}

func New() *PDF417Decoder {
	return &PDF417Decoder{}
}

// Decode декодирует баркод из изображения (п.4.1 ТЗ).
// Пробует все поддерживаемые gozxing форматы последовательно.
func (d *PDF417Decoder) Decode(_ context.Context, imageData []byte) (*domain.DecodedBarcode, error) {
	// Поддерживаем raster-форматы из ТЗ (PNG/JPEG/WebP) и SVG через
	// внутреннюю растризацию в bitmap перед декодированием.
	img, err := decodeImage(imageData)
	if err != nil {
		return nil, err
	}

	bounds := img.Bounds()
	if bounds.Dx() > MaxImageWidth || bounds.Dy() > MaxImageHeight {
		return nil, fmt.Errorf("decoder: image resolution %dx%d exceeds maximum %dx%d",
			bounds.Dx(), bounds.Dy(), MaxImageWidth, MaxImageHeight)
	}

	decodeStart := time.Now()
	rawData, format, err := d.decodeWithZxing(img)
	metrics.DecodeDurationMs.Observe(float64(time.Since(decodeStart).Milliseconds()))
	if err != nil {
		return nil, domain.NewDecodeFailedError(err)
	}

	return &domain.DecodedBarcode{
		RawData: rawData,
		Format:  format,
	}, nil
}

// ValidateRawText проверяет что декодированные данные похожи на AAMVA (п.5.5 ТЗ).
// При ErrGarbageData — сессия закрывается, обработка не продолжается.
func ValidateRawText(rawData string) error {
	// 1. Проверяем что это вообще похоже на AAMVA.
	if !strings.Contains(rawData, "@") && !strings.Contains(rawData, "ANSI ") {
		return domain.NewGarbageDataError()
	}

	// 2. Проверяем минимальный размер.
	if len(rawData) < 50 {
		return domain.NewGarbageDataError()
	}

	// 3. Проверяем ratio печатаемых символов (>= 0.8).
	// RS (0x1E), GS (0x1D), US (0x1F) — легальные служебные символы AAMVA (п.5.3.1 ТЗ).
	printableCount := 0
	for _, r := range rawData {
		if unicode.IsPrint(r) || r == 0x1E || r == 0x1D || r == 0x1F {
			printableCount++
		}
	}
	if float64(printableCount)/float64(len(rawData)) < 0.8 {
		return domain.NewGarbageDataError()
	}

	return nil
}

// NormalizeRawText очищает Raw Text от служебных символов ANSI/AAMVA (п.5.3 ТЗ).
//
// ВАЖНО: НЕ парсит на отдельные поля! Цель — 1:1 воссоздание оригинала (п.5.4 ТЗ).
//
// Служебные символы AAMVA (п.5.3.1 ТЗ):
//
//	@ (0x40)  — Compliance Indicator
//	\n (0x0A) — Line Feed, разделитель полей
//	\x1e (0x1E) — Record Separator
//	\r (0x0D) — Carriage Return, терминатор сегмента
//
// INPUT:  @\n\x1e\rANSI 636026080102DL00410279...DCSPULLEY\n...
// OUTPUT: ANSI636026080102DL00410279...DCSPULLEY\n...
func NormalizeRawText(rawData string) (string, error) {
	normalized := rawData

	// 1. Удаляем всё ДО маркера "ANSI" (Compliance Indicator + служебные байты).
	ansiIdx := strings.Index(normalized, "ANSI")
	if ansiIdx == -1 {
		return "", domain.NewGarbageDataError()
	}
	normalized = normalized[ansiIdx:]

	// 2. Убираем \r (CR) — в AAMVA разделитель сегментов, мешает воспроизведению.
	// \n (LF) оставляем — это разделитель элементов данных в AAMVA.
	normalized = strings.ReplaceAll(normalized, "\r", "")

	// 3. Удаляем trailing пробелы и неотображаемые символы.
	normalized = strings.TrimSpace(normalized)

	// 4. Валидация что заголовок ANSI/AAMVA корректен.
	if !strings.HasPrefix(normalized, "ANSI ") && !strings.HasPrefix(normalized, "ANSI6") {
		return "", domain.NewGarbageDataError()
	}

	// НЕ парсим на поля (DAC, DCS и т.д.)!
	// Возвращаем нормализованный Raw Text для точной репродукции баркода (п.5.4 ТЗ).
	return normalized, nil
}

// decodeWithZxing пробует все доступные gozxing-ридеры поочерёдно и возвращает
// первый успешный результат вместе с именем формата.
//
// Порядок попытки:
//  1. QR Code — наиболее распространённый 2D-формат
//  2. DataMatrix — второй по частоте 2D-формат
//  3. Aztec — используется в транспортных билетах
//  4. Code128 — самый распространённый линейный формат (в т.ч. GS1-128)
//  5. Code39, Code93, Codabar, ITF — прочие линейные форматы
//  6. EAN-13, EAN-8, UPC-A, UPC-E — ритейл-форматы
//
// PDF417 будет добавлен первым в список, как только gozxing реализует pdf417.Reader.
func (d *PDF417Decoder) decodeWithZxing(img image.Image) (rawText, format string, err error) {
	// ── Шаг 1: ZXing-cpp CGo — единственная реализация с PDF417 (п.3.1 ТЗ). ────
	// При CGO_ENABLED=1 (Docker / CI) декодирует все форматы включая PDF417.
	// При CGO_ENABLED=0 возвращает ошибку и управление передаётся gozxing-fallback.
	var primaryErr error
	if text, cgoFormat, cgoErr := cgoDecodePDF417(img); cgoErr == nil {
		return text, cgoFormat, nil
	} else {
		primaryErr = cgoErr
	}

	// ── Шаг 2: gozxing fallback — pure-Go, не поддерживает PDF417. ──────────────
	// Используется при CGO_ENABLED=0 (локальная разработка, unit-тесты).
	// Декодирует: QR, DataMatrix, Aztec, Code128, Code39/93, EAN-8/13, UPC, ITF, Codabar.
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", "", fmt.Errorf("gozxing: create bitmap: %w", err)
	}

	hints := map[gozxing.DecodeHintType]interface{}{
		gozxing.DecodeHintType_TRY_HARDER: true,
	}

	type namedReader struct {
		format string
		reader gozxing.Reader
	}

	readers := []namedReader{
		{"QR_CODE", qrcode.NewQRCodeReader()},
		{"DATA_MATRIX", datamatrix.NewDataMatrixReader()},
		{"AZTEC", aztec.NewAztecReader()},
		{"CODE_128", oned.NewCode128Reader()},
		{"CODE_39", oned.NewCode39Reader()},
		{"CODE_93", oned.NewCode93Reader()},
		{"EAN_13", oned.NewEAN13Reader()},
		{"EAN_8", oned.NewEAN8Reader()},
		{"UPC_A", oned.NewUPCAReader()},
		{"UPC_E", oned.NewUPCEReader()},
		{"ITF", oned.NewITFReader()},
		{"CODABAR", oned.NewCodaBarReader()},
	}

	var lastErr error
	for _, nr := range readers {
		result, e := nr.reader.Decode(bmp, hints)
		if e == nil && result != nil {
			return result.GetText(), nr.format, nil
		}
		lastErr = e
		nr.reader.Reset()
	}

	if lastErr != nil {
		if primaryErr != nil {
			return "", "", fmt.Errorf("zxing-cpp failed: %v; gozxing fallback failed: %w", primaryErr, lastErr)
		}
		return "", "", fmt.Errorf("gozxing: no barcode found: %w", lastErr)
	}
	if primaryErr != nil {
		return "", "", fmt.Errorf("zxing-cpp failed: %v; gozxing fallback failed: no barcode found", primaryErr)
	}
	return "", "", fmt.Errorf("gozxing: no barcode found")
}








