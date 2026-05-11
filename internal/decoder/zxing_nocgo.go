//go:build !cgo

package decoder

import (
	"fmt"
	"image"
)

// cgoDecodePDF417 — заглушка для сборки без CGo.
// PDF417 требует CGO_ENABLED=1 и установленного libzxing-dev (ZXing-cpp).
//
// Для включения PDF417-декодирования пересоберите с CGO_ENABLED=1:
//
//	CGO_ENABLED=1 go build ./...
//
// В Docker используйте Dockerfile из корня репозитория (debian-slim base).
func cgoDecodePDF417(_ image.Image) (string, string, error) {
	return "", "", fmt.Errorf("PDF417 decode requires CGO_ENABLED=1 with ZXing-cpp installed")
}


