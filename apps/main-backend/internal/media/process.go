package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"

	"github.com/gen2brain/webp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // WebP decode registration for image.DecodeConfig
)

const (
	maxUploadBytes  = 10 << 20 // 10 MB (REQUIREMENT §8.2)
	maxPixels       = 40_000_000
	maxDimension    = 12000
	longEdge        = 1600
	featuredWidth   = 1200
	featuredHeight  = 630
	avatarSize      = 512
	thumbWidth      = 400
	webpQuality     = 82
	dailyByteLimit  = 200 << 20
	defaultDailyMax = 50
)

var (
	errTooLarge    = errors.New("file too large")
	errUnsupported = errors.New("unsupported format")
	errTooBigImage = errors.New("image dimensions too large")
	errDecode      = errors.New("image decode failed")
)

// sniffFormat identifies the image format from magic bytes, never extension.
// SVG and everything else is rejected.
func sniffFormat(data []byte) (string, error) {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "jpeg", nil
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return "png", nil
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return "gif", nil
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "webp", nil
	default:
		return "", errUnsupported
	}
}

type processed struct {
	Main   []byte
	Thumb  []byte
	Width  int
	Height int
}

// processImage decodes, bounds-checks, resizes per purpose, and re-encodes to
// WebP. Re-encoding strips EXIF/metadata by construction; no original bytes
// are ever stored. EXIF auto-orientation is not applied (pure-Go limitation,
// documented) — phone photos with orientation tags may appear rotated until
// the editor step; flagged in PR.
func processImage(data []byte, purpose string) (*processed, error) {
	if len(data) > maxUploadBytes {
		return nil, errTooLarge
	}
	format, err := sniffFormat(data)
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errDecode
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxDimension || cfg.Height > maxDimension ||
		int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, errTooBigImage
	}
	var img image.Image
	switch format {
	case "jpeg":
		img, err = jpeg.Decode(bytes.NewReader(data))
	case "png":
		img, err = png.Decode(bytes.NewReader(data))
	case "gif":
		img, err = gif.Decode(bytes.NewReader(data)) // first frame only
	case "webp":
		img, err = webp.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return nil, errDecode
	}

	var main image.Image
	switch purpose {
	case "featured":
		main = cropResize(img, featuredWidth, featuredHeight)
	case "avatar":
		main = cropResize(img, avatarSize, avatarSize)
	default: // inline
		main = fitLongEdge(img, longEdge)
	}
	mainBytes, err := encodeWebP(main)
	if err != nil {
		return nil, err
	}
	thumb := fitWidth(main, thumbWidth)
	thumbBytes, err := encodeWebP(thumb)
	if err != nil {
		return nil, err
	}
	b := main.Bounds()
	return &processed{Main: mainBytes, Thumb: thumbBytes, Width: b.Dx(), Height: b.Dy()}, nil
}

func encodeWebP(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, webp.Options{Quality: webpQuality}); err != nil {
		return nil, fmt.Errorf("webp encode failed")
	}
	return buf.Bytes(), nil
}

// fitLongEdge downscales so the long edge is at most max; never upscales.
func fitLongEdge(img image.Image, max int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= max && h <= max {
		return img
	}
	if w >= h {
		return resize(img, max, h*max/w)
	}
	return resize(img, w*max/h, max)
}

func fitWidth(img image.Image, width int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= width {
		return img
	}
	return resize(img, width, h*width/w)
}

// cropResize center-crops to the target aspect, then resizes exactly.
// Upscales small images so featured/OG is always exactly 1200x630.
func cropResize(img image.Image, tw, th int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	// Largest centered rect with aspect tw:th.
	cw, ch := w, w*th/tw
	if ch > h {
		ch, cw = h, h*tw/th
	}
	x0 := b.Min.X + (w-cw)/2
	y0 := b.Min.Y + (h-ch)/2
	cropped := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(cropped, cropped.Bounds(), img, image.Pt(x0, y0), draw.Src)
	return resize(cropped, tw, th)
}

func resize(img image.Image, w, h int) image.Image {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Over, nil)
	return dst
}
