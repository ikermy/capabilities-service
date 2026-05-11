package decoder

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

const defaultSVGLongSide = 2048

// decodeImage загружает поддерживаемое входное изображение.
// Raster-форматы декодируются через image.Decode, SVG растрируется во внутренний bitmap.
func decodeImage(imageData []byte) (image.Image, error) {
	if sniffSVG(imageData) {
		img, err := rasterizeSVG(imageData)
		if err != nil {
			return nil, fmt.Errorf("decoder: invalid svg image: %w", err)
		}
		return img, nil
	}

	img, _, err := image.Decode(bytes.NewReader(imageData))
	if err != nil {
		return nil, fmt.Errorf("decoder: invalid image format: %w", err)
	}
	return img, nil
}

// sniffSVG определяет SVG по bytes, а не по extension/content-type.
// Допускает BOM, leading whitespace и XML-пролог.
func sniffSVG(data []byte) bool {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return false
	}

	limit := min(len(data), 1024)
	header := strings.ToLower(string(data[:limit]))
	return strings.Contains(header, "<svg")
}

// rasterizeSVG рендерит SVG в RGBA bitmap для дальнейшего декодирования.
// Для качества декодирования PDF417 рендер делается с увеличением до long side ~= 2048 px.
func rasterizeSVG(data []byte) (image.Image, error) {
	// Входные SVG от реальных генераторов/редакторов (например, Illustrator)
	// часто содержат служебные элементы вроде clipPath/defs. Для decoding-пайплайна
	// нам важен итоговый рендер barcode-графики, поэтому используем tolerant parsing.
	icon, err := oksvg.ReadIconStream(bytes.NewReader(data), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("parse svg: %w", err)
	}

	width, height := svgTargetSize(icon.ViewBox.W, icon.ViewBox.H)
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("invalid svg dimensions %dx%d", width, height)
	}
	if width > MaxImageWidth || height > MaxImageHeight {
		return nil, fmt.Errorf("svg render resolution %dx%d exceeds maximum %dx%d",
			width, height, MaxImageWidth, MaxImageHeight)
	}

	icon.SetTarget(0, 0, float64(width), float64(height))
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)

	scanner := rasterx.NewScannerGV(width, height, img, img.Bounds())
	dasher := rasterx.NewDasher(width, height, scanner)
	icon.Draw(dasher, 1.0)

	return img, nil
}

func svgTargetSize(viewBoxW, viewBoxH float64) (int, int) {
	if viewBoxW <= 0 || viewBoxH <= 0 {
		return defaultSVGLongSide, defaultSVGLongSide
	}

	longSide := math.Max(viewBoxW, viewBoxH)
	scale := float64(defaultSVGLongSide) / longSide
	width := int(math.Ceil(viewBoxW * scale))
	height := int(math.Ceil(viewBoxH * scale))

	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}

	if width > MaxImageWidth || height > MaxImageHeight {
		scale = math.Min(float64(MaxImageWidth)/viewBoxW, float64(MaxImageHeight)/viewBoxH)
		width = max(1, int(math.Ceil(viewBoxW*scale)))
		height = max(1, int(math.Ceil(viewBoxH*scale)))
	}

	return width, height
}


