//go:build cgo

package decoder

// #cgo CXXFLAGS: -std=c++17
// #cgo CPPFLAGS: -I/usr/local/include
// #cgo LDFLAGS: -L/usr/local/lib -lZXing
//
// #include <stdlib.h>
// #include <stdint.h>
//
// // Локальный C ABI над ZXing-cpp. Реализация находится в zxing_pdf417.cpp.
// extern int zxing_read_first_barcode(const uint8_t* data, int width, int height,
// 	char** out_text, char** out_format, char** out_error);
import "C"

import (
	"fmt"
	"image"
	"image/color"
	"unsafe"
)

// cgoDecodePDF417 декодирует баркод через минимальный локальный C ABI bridge
// поверх ZXing-cpp C++ API.
// Поддерживает все форматы включая PDF417 (п.3.1 ТЗ).
//
// Требования к окружению (Docker / CI):
//   - наличие заголовков ZXing-cpp в /usr/local/include/ZXing
//   - наличие libZXing.so в /usr/local/lib
//   - CGO_ENABLED=1 при сборке
//
// Изображение конвертируется в grayscale-luminance массив (ZXing::ImageFormat::Lum)
// перед передачей в локальный C++ bridge.
func cgoDecodePDF417(img image.Image) (rawText, format string, err error) {
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w == 0 || h == 0 {
		return "", "", fmt.Errorf("zxing-cpp: empty image")
	}

	// Конвертируем image.Image → линейный grayscale-массив (1 байт на пиксель).
	lum := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, _ := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			// Стандартная формула luma ITU-R BT.601 (uint32 → uint8).
			gray := color.GrayModel.Convert(color.RGBA{
				R: uint8(r >> 8),
				G: uint8(g >> 8),
				B: uint8(b >> 8),
				A: 255,
			}).(color.Gray)
			lum[y*w+x] = gray.Y
		}
	}

	cData := (*C.uint8_t)(unsafe.Pointer(&lum[0]))
	var cText *C.char
	var cFormat *C.char
	var cErr *C.char

	ok := C.zxing_read_first_barcode(cData, C.int(w), C.int(h), &cText, &cFormat, &cErr)
	if cText != nil {
		defer C.free(unsafe.Pointer(cText))
	}
	if cFormat != nil {
		defer C.free(unsafe.Pointer(cFormat))
	}
	if cErr != nil {
		defer C.free(unsafe.Pointer(cErr))
	}

	if ok == 0 {
		if cErr != nil {
			return "", "", fmt.Errorf("zxing-cpp: %s", C.GoString(cErr))
		}
		return "", "", fmt.Errorf("zxing-cpp: no barcode found")
	}

	return C.GoString(cText), C.GoString(cFormat), nil
}




