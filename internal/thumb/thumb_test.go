package thumb

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writePNG(t *testing.T, dir string, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{200, 40, 40, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "big.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestShrinkKeepsAspectRatioAndColour(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for i := range src.Pix {
		src.Pix[i] = 255 // opaque white
	}
	out := Shrink(src, 100)
	if got := out.Bounds(); got.Dx() != 100 || got.Dy() != 50 {
		t.Errorf("size = %dx%d, want 100x50", got.Dx(), got.Dy())
	}
	if r, g, b, _ := out.At(10, 10).RGBA(); r != 0xffff || g != 0xffff || b != 0xffff {
		t.Errorf("white should stay white, got %x %x %x", r, g, b)
	}
}

func TestShrinkLeavesSmallImagesAlone(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 50, 50))
	if Shrink(src, 100) != image.Image(src) {
		t.Error("an image smaller than the target must be returned as is")
	}
}

func TestGetCreatesThenReusesCache(t *testing.T) {
	dir := t.TempDir()
	src := writePNG(t, dir, 800, 600)
	svc := New(filepath.Join(dir, "cache"), 2)

	first, err := svc.Get(src, 200)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(first)
	cfg, err := jpeg.DecodeConfig(f)
	f.Close()
	if err != nil || cfg.Width != 200 || cfg.Height != 150 {
		t.Fatalf("thumbnail = %+v, %v; want a 200x150 JPEG", cfg, err)
	}

	second, err := svc.Get(src, 200)
	if err != nil || second != first {
		t.Errorf("second call should reuse the cached file: %q vs %q (%v)", second, first, err)
	}
}

func TestGetClampsWidth(t *testing.T) {
	dir := t.TempDir()
	src := writePNG(t, dir, 1300, 300)
	svc := New(filepath.Join(dir, "cache"), 1)

	path, err := svc.Get(src, 99999)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(path)
	defer f.Close()
	if cfg, _ := jpeg.DecodeConfig(f); cfg.Width != MaxWidth {
		t.Errorf("width = %d, want clamped to %d", cfg.Width, MaxWidth)
	}
}

func TestGetUnsupportedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fake.png")
	os.WriteFile(path, []byte("not an image"), 0o644)
	if _, err := New(filepath.Join(dir, "cache"), 1).Get(path, 100); !errors.Is(err, ErrUnsupported) {
		t.Errorf("got %v, want ErrUnsupported", err)
	}
}
