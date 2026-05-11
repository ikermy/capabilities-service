package decoder

import (
	"context"
	"strings"
	"testing"
)

const sampleInlineSVG = `<?xml version="1.0" encoding="utf-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="100" height="40" viewBox="0 0 100 40">
  <rect width="100" height="40" fill="white"/>
  <rect x="0" y="0" width="10" height="40" fill="black"/>
  <rect x="15" y="0" width="5" height="40" fill="black"/>
  <rect x="25" y="0" width="12" height="40" fill="black"/>
  <rect x="45" y="0" width="6" height="40" fill="black"/>
  <rect x="58" y="0" width="18" height="40" fill="black"/>
  <rect x="82" y="0" width="8" height="40" fill="black"/>
</svg>`

const sampleAAMVARaw = "@\n\x1e\rANSI 636025080002DL00410268ZP03090030DLDAQ99999999\n" +
	"DCSSAMPLE\n" +
	"DDEU\n" +
	"DACJANICE\n" +
	"DDFU\n" +
	"DADANN\n" +
	"DDGU\n" +
	"DCAC\n" +
	"DCBNONE\n" +
	"DCDNONE\n" +
	"DBD10052015\n" +
	"DBB08041969\n" +
	"DBA08042023\n" +
	"DBC2\n" +
	"DAU066 IN\n" +
	"DAYBRO\n" +
	"DAG123 MAIN STREET\n" +
	"DAIHARRISBURG\n" +
	"DAJPA\n" +
	"DAK171010000  \n" +
	"DCF1234567890123456789012345\n" +
	"DCGUSA\n" +
	"DCK1234567890123456\n" +
	"DDB10012015\n" +
	"DDK1\n" +
	"DDL1\n\r" +
	"ZPZPAN\n" +
	"ZPB00\n" +
	"ZPC123\n\r" +
	"ZPDNONE"

// ─── ValidateRawText ─────────────────────────────────────────────────────────

func TestValidateRawText_ValidAAMVA(t *testing.T) {
	// минимальная строка, похожая на AAMVA: содержит "@", длина >= 50, ratio > 0.8
	raw := "@\n\x1e\rANSI 636026080102DL00410279ZA032000" // 40+ chars
	raw += "DLDAQH71408696\nDCSPULLEY\n"
	if err := ValidateRawText(raw); err != nil {
		t.Errorf("expected valid AAMVA to pass, got: %v", err)
	}
}

func TestValidateRawText_ProvidedSample(t *testing.T) {
	if err := ValidateRawText(sampleAAMVARaw); err != nil {
		t.Fatalf("expected provided AAMVA sample to pass validation, got: %v", err)
	}
}

func TestValidateRawText_MissingAAMVAMarker(t *testing.T) {
	raw := strings.Repeat("x", 60) // нет ни "@" ни "ANSI "
	if err := ValidateRawText(raw); err == nil {
		t.Error("expected error for non-AAMVA data, got nil")
	}
}

func TestValidateRawText_TooShort(t *testing.T) {
	raw := "@ANSI short"
	if err := ValidateRawText(raw); err == nil {
		t.Error("expected error for short data, got nil")
	}
}

func TestValidateRawText_TooManyBinaryBytes(t *testing.T) {
	// строка с большим количеством non-printable символов — > 20% мусора
	raw := "@ANSI " + strings.Repeat("\x00", 100)
	if err := ValidateRawText(raw); err == nil {
		t.Error("expected garbage data error for binary payload, got nil")
	}
}

// ─── NormalizeRawText ─────────────────────────────────────────────────────────

func TestNormalizeRawText_StripsLeadingChars(t *testing.T) {
	raw := "@\n\x1e\rANSI 636026080102DL00410279\nDCSPULLEY\n"
	got, err := NormalizeRawText(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(got, "ANSI ") && !strings.HasPrefix(got, "ANSI6") {
		t.Errorf("normalized text should start with ANSI, got: %q", got[:10])
	}
	if strings.Contains(got, "\r") {
		t.Error("normalized text should not contain CR (\\r)")
	}
}

func TestNormalizeRawText_NoANSIMarker(t *testing.T) {
	_, err := NormalizeRawText("garbage data without marker")
	if err == nil {
		t.Error("expected error when ANSI marker is absent")
	}
}

func TestNormalizeRawText_InvalidHeader(t *testing.T) {
	// ANSI присутствует, но заголовок не "ANSI " и не "ANSI6"
	raw := "ANSIxyz some data"
	_, err := NormalizeRawText(raw)
	if err == nil {
		t.Error("expected error for invalid ANSI header")
	}
}

func TestNormalizeRawText_ANSI6Prefix(t *testing.T) {
	// формат "ANSI6..." (без пробела) — тоже валидный (п.5.3.1 ТЗ)
	raw := "ANSI636026080102DL00410279\nDCSPULLEY\n"
	got, err := NormalizeRawText(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(got, "ANSI6") {
		t.Errorf("expected ANSI6 prefix, got: %q", got[:6])
	}
}

func TestNormalizeRawText_ProvidedSample(t *testing.T) {
	got, err := NormalizeRawText(sampleAAMVARaw)
	if err != nil {
		t.Fatalf("expected provided sample to normalize, got: %v", err)
	}
	if !strings.HasPrefix(got, "ANSI ") {
		t.Fatalf("expected normalized sample to start with 'ANSI ', got: %q", got[:8])
	}
	if strings.Contains(got, "\r") {
		t.Fatal("normalized sample should not contain carriage returns")
	}
	if !strings.Contains(got, "DLDAQ99999999") {
		t.Fatal("normalized sample should preserve DLDAQ field")
	}
	if !strings.Contains(got, "DCSSAMPLE") {
		t.Fatal("normalized sample should preserve DCS field")
	}
	if !strings.Contains(got, "ZPDNONE") {
		t.Fatal("normalized sample should preserve optional ZP field block")
	}
}

// ─── Decode — негативные кейсы ────────────────────────────────────────────────

func TestDecode_InvalidImageBytes(t *testing.T) {
	d := New()
	_, err := d.Decode(context.Background(), []byte("not an image"))
	if err == nil {
		t.Error("expected error for invalid image bytes, got nil")
	}
}

func TestDecode_OversizedImage(t *testing.T) {
	// генерируем минимальный валидный PNG 5000×5000 — превышает MaxImageWidth/Height
	img := makeTestPNG(t, 5000, 5000)
	d := New()
	_, err := d.Decode(context.Background(), img)
	if err == nil {
		t.Error("expected error for oversized image, got nil")
	}
}

func TestDecode_BlankImage_NoBarcode(t *testing.T) {
	// чистое белое изображение — не содержит баркода
	img := makeTestPNG(t, 100, 100)
	d := New()
	_, err := d.Decode(context.Background(), img)
	if err == nil {
		t.Error("expected decode error for blank image, got nil")
	}
}

func TestSniffSVG_WithXMLHeaderAndWhitespace(t *testing.T) {
	data := []byte("  \n\t<?xml version=\"1.0\"?><svg xmlns=\"http://www.w3.org/2000/svg\"></svg>")
	if !sniffSVG(data) {
		t.Fatal("expected SVG to be detected")
	}
}

func TestDecodeImage_SVG(t *testing.T) {
	img, err := decodeImage([]byte(sampleInlineSVG))
	if err != nil {
		t.Fatalf("expected inline SVG to rasterize, got error: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 2048 {
		t.Fatalf("expected rasterized SVG width 2048, got %d", b.Dx())
	}
	if b.Dy() <= 0 || b.Dy() > MaxImageHeight {
		t.Fatalf("unexpected rasterized SVG height: %d", b.Dy())
	}
}



