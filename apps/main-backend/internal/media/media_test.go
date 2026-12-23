package media

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"strings"
	"testing"
	"time"
)

func noisyImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewSource(42))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256)), 255})
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSniffFormat(t *testing.T) {
	var jpg bytes.Buffer
	_ = jpeg.Encode(&jpg, noisyImage(10, 10), nil)
	var gf bytes.Buffer
	_ = gif.Encode(&gf, noisyImage(10, 10), nil)
	cases := map[string][]byte{
		"jpeg": jpg.Bytes(), "png": encodePNG(t, noisyImage(10, 10)), "gif": gf.Bytes(),
		"webp": append([]byte("RIFF\x00\x00\x00\x00WEBP"), 0),
	}
	for want, data := range cases {
		got, err := sniffFormat(data)
		if err != nil || got != want {
			t.Errorf("sniff = %q,%v want %s", got, err, want)
		}
	}
	if _, err := sniffFormat([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)); err == nil {
		t.Error("svg accepted")
	}
	if _, err := sniffFormat([]byte("not an image")); err == nil {
		t.Error("garbage accepted")
	}
}

func TestProcessDimensions(t *testing.T) {
	bigImg := image.NewRGBA(image.Rect(0, 0, 3200, 1200))
	for y := 0; y < 1200; y++ {
		for x := 0; x < 3200; x++ {
			bigImg.Set(x, y, color.RGBA{uint8(x % 256), uint8(y % 256), 128, 255})
		}
	}
	big := encodePNG(t, bigImg)
	p, err := processImage(big, "inline")
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 1600 || p.Height != 600 {
		t.Errorf("inline = %dx%d want 1600x600", p.Width, p.Height)
	}
	noisy := encodePNG(t, noisyImage(800, 600))
	np, err := processImage(noisy, "inline")
	if err != nil {
		t.Fatal(err)
	}
	if len(np.Main) >= len(noisy) {
		t.Errorf("webp %d not smaller than png %d", len(np.Main), len(noisy))
	}
	if string(p.Main[:4]) != "RIFF" || string(p.Main[8:12]) != "WEBP" {
		t.Error("output not webp")
	}
	thumbCfg, _, err := image.DecodeConfig(bytes.NewReader(p.Thumb))
	if err != nil || thumbCfg.Width != 400 {
		t.Errorf("thumb width = %d err=%v", thumbCfg.Width, err)
	}

	small := encodePNG(t, noisyImage(300, 200))
	p, err = processImage(small, "inline")
	if err != nil || p.Width != 300 || p.Height != 200 {
		t.Errorf("no-upscale = %dx%d err=%v", p.Width, p.Height, err)
	}
	p, err = processImage(small, "featured")
	if err != nil || p.Width != 1200 || p.Height != 630 {
		t.Errorf("featured = %dx%d err=%v", p.Width, p.Height, err)
	}
	p, err = processImage(encodePNG(t, noisyImage(1000, 500)), "avatar")
	if err != nil || p.Width != 512 || p.Height != 512 {
		t.Errorf("avatar = %dx%d err=%v", p.Width, p.Height, err)
	}
}

func TestMetadataStripped(t *testing.T) {
	var jpg bytes.Buffer
	_ = jpeg.Encode(&jpg, noisyImage(100, 80), nil)
	raw := jpg.Bytes()
	// Inject an APP1 EXIF segment after SOI.
	exif := []byte("Exif\x00\x00FAKEGPSDATA")
	seg := []byte{0xFF, 0xE1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}
	withExif := append(append(append([]byte{}, raw[:2]...), seg...), append(exif, raw[2:]...)...)
	p, err := processImage(withExif, "inline")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(p.Main, []byte("FAKEGPSDATA")) || bytes.Contains(p.Main, []byte("Exif")) {
		t.Error("EXIF survived re-encode")
	}
}

func TestProcessRejects(t *testing.T) {
	if _, err := processImage(make([]byte, maxUploadBytes+1), "inline"); err != errTooLarge {
		t.Errorf("oversize err = %v", err)
	}
	if _, err := processImage([]byte("<svg></svg>"), "inline"); err != errUnsupported {
		t.Errorf("svg err = %v", err)
	}
}

func TestRandomKey(t *testing.T) {
	k1, t1, err := randomKey(time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(k1, "media/2026/12/") || !strings.HasSuffix(k1, ".webp") ||
		!strings.HasSuffix(t1, "-thumb.webp") {
		t.Errorf("keys = %q %q", k1, t1)
	}
	k2, _, _ := randomKey(time.Now())
	if k1 == k2 {
		t.Error("keys collide")
	}
}
