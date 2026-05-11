package watermark

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/disintegration/imaging"
	"github.com/golang/freetype"
	"github.com/golang/freetype/truetype"
	"github.com/ikermy/capabilities-service/internal/config"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
)

// Applier — реализация нанесения watermark на демо-результаты (п.9 ТЗ).
//
// Типы watermark (п.9.2 ТЗ):
//   - Text overlay "DEMO - barcode.site" — всегда, под углом -30°
//   - Diagonal stripe — всегда
//   - Reduced quality — всегда
type Applier struct {
	config     config.WatermarkConfig
	httpClient *http.Client
	font       *truetype.Font
}

func New(cfg config.WatermarkConfig) *Applier {
	// Загружаем встроенный шрифт Go Regular (входит в golang.org/x/image).
	f, err := truetype.Parse(goregular.TTF)
	if err != nil {
		// Не должно происходить — шрифт встроен в бинарник.
		panic(fmt.Sprintf("watermark: parse built-in font: %v", err))
	}
	return &Applier{
		config:     cfg,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		font:       f,
	}
}

// ApplyToURL скачивает изображение по imageUrl, накладывает watermark, возвращает PNG bytes (п.9.3 ТЗ).
func (a *Applier) ApplyToURL(ctx context.Context, imageURL string) ([]byte, error) {
	// 1. Скачиваем изображение по URL.
	img, err := a.downloadImage(ctx, imageURL)
	if err != nil {
		return nil, fmt.Errorf("watermark: download image: %w", err)
	}

	// 2. Накладываем watermark.
	watermarked, err := a.Apply(img)
	if err != nil {
		return nil, fmt.Errorf("watermark: apply: %w", err)
	}

	// 3. Снижаем качество — resize 75% (п.9.2 ТЗ: Reduced quality).
	reduced := imaging.Resize(watermarked, watermarked.Bounds().Dx()*3/4, 0, imaging.Linear)

	// 4. Энкодим в PNG.
	var buf bytes.Buffer
	if err := png.Encode(&buf, reduced); err != nil {
		return nil, fmt.Errorf("watermark: encode png: %w", err)
	}
	return buf.Bytes(), nil
}

// Apply накладывает watermark на изображение (п.9.3 ТЗ).
func (a *Applier) Apply(img image.Image) (image.Image, error) {
	bounds := img.Bounds()
	result := image.NewRGBA(bounds)

	// 1. Копируем оригинал.
	draw.Draw(result, bounds, img, image.Point{}, draw.Src)

	// 2. Diagonal stripe (п.9.2 ТЗ).
	a.drawDiagonalStripes(result, bounds)

	// 3. Text overlay под углом -30° через freetype (п.9.2, п.9.3 ТЗ).
	// a.config.Text == cfg.Watermark.Text; дефолт задан в config.go через ENV WATERMARK_TEXT.
	text := a.config.Text
	if text == "" {
		text = "DEMO - barcode.site" // последний резерв если ENV не задан
	}
	fontSize := a.config.FontSize
	if fontSize <= 0 {
		fontSize = 24
	}
	if err := a.drawRotatedText(result, bounds, text, fontSize); err != nil {
		return nil, fmt.Errorf("watermark: draw text: %w", err)
	}

	return result, nil
}

// drawDiagonalStripes рисует полупрозрачные диагональные полосы (п.9.3 ТЗ).
func (a *Applier) drawDiagonalStripes(dst *image.RGBA, bounds image.Rectangle) {
	// Цвет watermark с прозрачностью (Opacity 0.5 = alpha 128, п.9.3 ТЗ).
	stripeColor := a.parseColor(uint8(a.config.Opacity * 255))

	// Рисуем диагональные линии каждые 80px.
	angleRad := a.config.Angle * math.Pi / 180

	for y := -bounds.Dy(); y < bounds.Dy()*2; y += 80 {
		for x := 0; x < bounds.Dx(); x++ {
			// Рисуем тонкую полосу шириной 2px по диагонали.
			py := y + int(float64(x)*math.Tan(angleRad))
			for dy := 0; dy < 2; dy++ {
				plotY := py + dy
				if plotY >= 0 && plotY < bounds.Dy() {
					dst.SetRGBA(x, plotY, stripeColor)
				}
			}
		}
	}
}

// drawRotatedText рисует текст под углом angle (default -30°) через freetype.
// Алгоритм: рендерим текст в off-screen буфер → поворачиваем на angle → compositing на dst.
func (a *Applier) drawRotatedText(dst *image.RGBA, bounds image.Rectangle, text string, fontSize float64) error {
	angleRad := a.config.Angle * math.Pi / 180
	if angleRad == 0 {
		angleRad = -30 * math.Pi / 180
	}
	cosA := math.Cos(angleRad)
	sinA := math.Sin(angleRad)

	opacity := a.config.Opacity
	if opacity <= 0 {
		opacity = 0.5
	}
	alpha := uint8(opacity * 255)
	textRGBA := a.parseColor(alpha)

	// Измеряем ширину текста в пикселях для шага повтора.
	face := truetype.NewFace(a.font, &truetype.Options{Size: fontSize, DPI: 72})
	defer func() { _ = face.Close() }()
	textWidthFixed := fixed.Int26_6(0)
	for _, r := range text {
		adv, ok := face.GlyphAdvance(r)
		if ok {
			textWidthFixed += adv
		}
	}
	textWidth := int(textWidthFixed>>6) + 10

	// Шаг по строкам с учётом угла.
	stepY := int(fontSize * 3.5) // межстрочный интервал
	stepX := int(float64(stepY) / math.Abs(math.Tan(angleRad)))

	// Рисуем текст несколькими проходами, покрывая всё изображение.
	for startY := -bounds.Dy(); startY < bounds.Dy()*2; startY += stepY {
		for startX := -textWidth * 2; startX < bounds.Dx()+textWidth; startX += textWidth + stepX {
			a.renderTextAt(dst, bounds, text, fontSize, startX, startY, cosA, sinA, textRGBA)
		}
	}
	return nil
}

// renderTextAt рисует одну строку текста с поворотом вокруг начальной точки (x0, y0).
func (a *Applier) renderTextAt(
	dst *image.RGBA, bounds image.Rectangle,
	text string, fontSize float64,
	x0, y0 int,
	cosA, sinA float64,
	col color.RGBA,
) {
	// Рендерим текст в маленький off-screen RGBA буфер.
	face := truetype.NewFace(a.font, &truetype.Options{Size: fontSize, DPI: 72})
	defer func() { _ = face.Close() }()

	// Вычисляем размер off-screen буфера.
	lineH := int(fontSize * 1.5)
	textWidthFixed := fixed.Int26_6(0)
	for _, r := range text {
		adv, ok := face.GlyphAdvance(r)
		if ok {
			textWidthFixed += adv
		}
	}
	tw := int(textWidthFixed>>6) + 4

	offscreen := image.NewRGBA(image.Rect(0, 0, tw, lineH))

	// Рисуем текст в offscreen через freetype context.
	ctx := freetype.NewContext()
	ctx.SetDPI(72)
	ctx.SetFont(a.font)
	ctx.SetFontSize(fontSize)
	ctx.SetDst(offscreen)
	ctx.SetSrc(image.NewUniform(col))
	ctx.SetClip(offscreen.Bounds())

	pt := freetype.Pt(0, int(fontSize))
	if _, err := ctx.DrawString(text, pt); err != nil {
		return
	}

	// Переносим пиксели offscreen в dst с поворотом.
	for py := 0; py < lineH; py++ {
		for px := 0; px < tw; px++ {
			src := offscreen.RGBAAt(px, py)
			if src.A == 0 {
				continue
			}
			// Поворот точки (px, py) вокруг (0, 0) на угол a.
			rx := float64(px)*cosA - float64(py)*sinA
			ry := float64(px)*sinA + float64(py)*cosA

			dstX := x0 + int(math.Round(rx))
			dstY := y0 + int(math.Round(ry))

			if dstX < bounds.Min.X || dstX >= bounds.Max.X ||
				dstY < bounds.Min.Y || dstY >= bounds.Max.Y {
				continue
			}

			// Alpha blending.
			bg := dst.RGBAAt(dstX, dstY)
			blended := alphaBlend(bg, src)
			dst.SetRGBA(dstX, dstY, blended)
		}
	}
}

// parseColor парсит hex-цвет из config.Color (например "#FF0000") с учётом opacity.
// При ошибке парсинга возвращает красный цвет по умолчанию (п.9.3 ТЗ).
func (a *Applier) parseColor(alpha uint8) color.RGBA {
	s := strings.TrimPrefix(a.config.Color, "#")
	if len(s) == 6 {
		b, err := hex.DecodeString(s)
		if err == nil {
			return color.RGBA{R: b[0], G: b[1], B: b[2], A: alpha}
		}
	}
	// fallback: red
	return color.RGBA{R: 255, G: 0, B: 0, A: alpha}
}

// alphaBlend выполняет стандартный alpha-over compositing.
func alphaBlend(bg, fg color.RGBA) color.RGBA {
	fa := float64(fg.A) / 255.0
	ba := float64(bg.A) / 255.0
	oa := fa + ba*(1-fa)
	if oa == 0 {
		return color.RGBA{}
	}
	blend := func(f, b uint8) uint8 {
		return uint8((float64(f)*fa + float64(b)*ba*(1-fa)) / oa)
	}
	return color.RGBA{
		R: blend(fg.R, bg.R),
		G: blend(fg.G, bg.G),
		B: blend(fg.B, bg.B),
		A: uint8(oa * 255),
	}
}

// downloadImage скачивает изображение по URL с timeout.
func (a *Applier) downloadImage(ctx context.Context, imageURL string) (image.Image, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build download request: %w", err)
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download image: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download image returned %d", resp.StatusCode)
	}

	// Ограничиваем чтение 10MB.
	limited := io.LimitReader(resp.Body, 10*1024*1024)
	img, _, err := image.Decode(limited)
	if err != nil {
		return nil, fmt.Errorf("decode downloaded image: %w", err)
	}
	return img, nil
}

// ─── Mock applier ─────────────────────────────────────────────────────────────

type MockApplier struct{}

func NewMockApplier() *MockApplier { return &MockApplier{} }

func (m *MockApplier) ApplyToURL(_ context.Context, _ string) ([]byte, error) {
	// В mock просто возвращаем пустой PNG — watermark не накладывается.
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes(), nil
}
