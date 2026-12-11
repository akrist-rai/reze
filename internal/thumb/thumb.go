// Package thumb makes small JPEG previews of images and keeps them in a
// cache folder, so the grid does not have to download full-size photos.
//
// How a request flows:
//
//	Get(path, width)
//	  -> cache key from (path, size, modified time, width)
//	  -> cache hit?  return the cached file
//	  -> miss:       decode, shrink, encode, write to the cache, return it
//
// Because the modified time is part of the key, editing an image makes a
// new thumbnail automatically and the old one is simply never asked for again.
package thumb

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // registered so image.Decode understands GIF, JPEG and PNG
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
)

// ErrUnsupported means we cannot decode this kind of file (SVG, WebP, ...).
// The browser then falls back to showing the original.
var ErrUnsupported = errors.New("cannot make a thumbnail of this file")

// Limits keep one request from using unbounded memory or disk.
const (
	MinWidth = 32
	MaxWidth = 1200
)

// Service creates and caches thumbnails.
type Service struct {
	cacheDir string
	slots    chan struct{} // a counting semaphore: at most cap(slots) resizes at once
}

// New returns a Service that stores thumbnails in cacheDir and runs at most
// `workers` resizes at the same time. Decoding a photo takes a lot of memory,
// so a page with 100 thumbnails must not decode 100 photos simultaneously.
func New(cacheDir string, workers int) *Service {
	return &Service{cacheDir: cacheDir, slots: make(chan struct{}, workers)}
}

// Get returns the path of a cached JPEG at most width pixels wide for the
// image at absPath, creating it if needed.
func (s *Service) Get(absPath string, width int) (string, error) {
	width = min(max(width, MinWidth), MaxWidth)

	info, err := os.Stat(absPath)
	if err != nil {
		return "", err
	}
	cached := filepath.Join(s.cacheDir, key(absPath, info, width)+".jpg")
	if _, err := os.Stat(cached); err == nil {
		return cached, nil // cache hit
	}

	s.slots <- struct{}{}        // wait for a free slot...
	defer func() { <-s.slots }() // ...and give it back when done

	// Another request may have made it while we waited for the slot.
	if _, err := os.Stat(cached); err == nil {
		return cached, nil
	}
	if err := s.render(absPath, cached, width); err != nil {
		return "", err
	}
	return cached, nil
}

func key(absPath string, info os.FileInfo, width int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d|%d", absPath, info.Size(), info.ModTime().UnixNano(), width)))
	return hex.EncodeToString(sum[:16])
}

func (s *Service) render(srcPath, dstPath string, width int) error {
	file, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer file.Close()

	src, _, err := image.Decode(file)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	small := Shrink(src, width)

	if err := os.MkdirAll(s.cacheDir, 0o755); err != nil {
		return fmt.Errorf("create thumbnail folder: %w", err)
	}
	// Write to a temporary file, then rename. A reader can never see a
	// half-written thumbnail, because rename is atomic.
	tmp, err := os.CreateTemp(s.cacheDir, "tmp-*.jpg")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // harmless after a successful rename
	if err := jpeg.Encode(tmp, small, &jpeg.Options{Quality: 82}); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dstPath)
}

// Shrink scales src down so it is at most width pixels wide, keeping the
// aspect ratio. Images that are already small are returned unchanged.
//
// Each output pixel is the average of a few samples from the source area it
// covers (a box filter). That avoids the jagged look of picking one pixel,
// and sampling a fixed grid keeps it fast on 20 megapixel photos.
func Shrink(src image.Image, width int) image.Image {
	b := src.Bounds()
	if b.Dx() <= width {
		return src
	}
	height := max(1, b.Dy()*width/b.Dx())
	dst := image.NewRGBA(image.Rect(0, 0, width, height))

	scaleX := float64(b.Dx()) / float64(width)
	scaleY := float64(b.Dy()) / float64(height)
	const grid = 3 // grid x grid samples per output pixel

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			var r, g, bl, a uint32
			for sy := 0; sy < grid; sy++ {
				for sx := 0; sx < grid; sx++ {
					px := b.Min.X + int((float64(x)+(float64(sx)+0.5)/grid)*scaleX)
					py := b.Min.Y + int((float64(y)+(float64(sy)+0.5)/grid)*scaleY)
					cr, cg, cb, ca := src.At(px, py).RGBA()
					r, g, bl, a = r+cr, g+cg, bl+cb, a+ca
				}
			}
			n := uint32(grid * grid)
			dst.Set(x, y, color.RGBA64{uint16(r / n), uint16(g / n), uint16(bl / n), uint16(a / n)})
		}
	}
	return dst
}
