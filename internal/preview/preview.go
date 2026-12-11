// Package preview decides HOW a file can be shown in the browser and reads
// the part of a text file the viewer needs.
//
// It answers two questions:
//
//	Detect:   "what kind of thing is this?"  (image, video, text, ...)
//	ReadText: "give me the first part of this text file, safely"
//
// Like the other lower packages it knows nothing about HTTP.
package preview

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif" // imported for its side effect: it teaches image.DecodeConfig the GIF format
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Kind tells the front end which viewer to use.
type Kind string

const (
	Image Kind = "image"
	Video Kind = "video"
	Audio Kind = "audio"
	PDF   Kind = "pdf"
	Text  Kind = "text"
	None  Kind = "none" // no viewer: offer a download instead
)

// byExtension lists the extensions we recognise. Text-like files that are
// not listed here are still caught by the content sniffing in Detect.
var byExtension = map[string]Kind{
	".jpg": Image, ".jpeg": Image, ".png": Image, ".gif": Image,
	".webp": Image, ".svg": Image, ".bmp": Image, ".avif": Image,

	".mp4": Video, ".webm": Video, ".mov": Video, ".m4v": Video, ".ogv": Video,

	".mp3": Audio, ".wav": Audio, ".ogg": Audio, ".m4a": Audio, ".flac": Audio,

	".pdf": PDF,

	".txt": Text, ".md": Text, ".csv": Text, ".tsv": Text, ".json": Text, ".yaml": Text,
	".yml": Text, ".toml": Text, ".xml": Text, ".html": Text, ".css": Text,
	".js": Text, ".ts": Text, ".go": Text, ".py": Text, ".c": Text, ".h": Text,
	".rs": Text, ".java": Text, ".sh": Text, ".sql": Text, ".log": Text, ".ini": Text,
}

// MaxTextBytes is how much of a text file the viewer loads. Bigger files are
// cut off (and flagged), so opening a 2 GB log cannot exhaust memory.
const MaxTextBytes = 256 * 1024

// sniffBytes is how much of an unknown file we look at to guess whether it is text.
const sniffBytes = 512

// Detect returns the Kind of the file at absPath.
// A known extension wins; otherwise the first bytes decide between Text and None.
func Detect(absPath string) (Kind, error) {
	if kind, ok := byExtension[strings.ToLower(filepath.Ext(absPath))]; ok {
		return kind, nil
	}

	file, err := os.Open(absPath)
	if err != nil {
		return None, fmt.Errorf("open file: %w", err)
	}
	defer file.Close()

	head := make([]byte, sniffBytes)
	n, err := file.Read(head)
	if err != nil && err != io.EOF {
		return None, fmt.Errorf("read file: %w", err)
	}
	if looksLikeText(head[:n]) {
		return Text, nil
	}
	return None, nil
}

// looksLikeText is a simple heuristic: text has no NUL bytes and is valid UTF-8.
// (A multi-byte character cut in half at the end of the sample is tolerated.)
func looksLikeText(sample []byte) bool {
	if len(sample) == 0 || bytes.IndexByte(sample, 0) >= 0 {
		return false
	}
	for i := 0; i < utf8.UTFMax && len(sample) > 0 && !utf8.Valid(sample); i++ {
		sample = sample[:len(sample)-1]
	}
	return utf8.Valid(sample)
}

// TextContent is the part of a text file the viewer shows.
type TextContent struct {
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"` // true when the file is longer than what we loaded
	Language  string `json:"language"`  // file extension without the dot, e.g. "go"; "text" if none
}

// ReadText loads at most MaxTextBytes from the start of the file.
func ReadText(absPath string) (TextContent, error) {
	file, err := os.Open(absPath)
	if err != nil {
		return TextContent{}, fmt.Errorf("open file: %w", err)
	}
	defer file.Close()

	// Read one byte more than the limit: if we get it, the file is longer.
	data, err := io.ReadAll(io.LimitReader(file, MaxTextBytes+1))
	if err != nil {
		return TextContent{}, fmt.Errorf("read file: %w", err)
	}

	truncated := len(data) > MaxTextBytes
	if truncated {
		data = data[:MaxTextBytes]
	}

	return TextContent{
		// ToValidUTF8 replaces broken bytes (including a character cut in
		// half by truncation) so the JSON we send is always valid.
		Content:   strings.ToValidUTF8(string(data), "�"),
		Truncated: truncated,
		Language:  language(absPath),
	}, nil
}

func language(path string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" {
		return "text"
	}
	return ext
}

// ImageInfo is the pixel size of an image.
type ImageInfo struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// ReadImageInfo reports the dimensions of a PNG, JPEG or GIF.
//
// image.DecodeConfig reads only the file header, so this is cheap even for
// huge photos. The blank imports above register the decoders; for any other
// format (SVG, WebP, ...) we return ok=false and the viewer simply omits the size.
func ReadImageInfo(absPath string) (info ImageInfo, ok bool) {
	file, err := os.Open(absPath)
	if err != nil {
		return ImageInfo{}, false
	}
	defer file.Close()

	cfg, _, err := image.DecodeConfig(file)
	if err != nil {
		return ImageInfo{}, false
	}
	return ImageInfo{Width: cfg.Width, Height: cfg.Height}, true
}
