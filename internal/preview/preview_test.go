package preview

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDetect(t *testing.T) {
	tests := []struct {
		name string
		file string
		data []byte
		want Kind
	}{
		{"image by extension", "cat.PNG", []byte{0}, Image},
		{"pdf by extension", "doc.pdf", []byte{0}, PDF},
		{"video by extension", "clip.mp4", []byte{0}, Video},
		{"known text extension", "main.go", []byte("package main"), Text},
		{"unknown extension but text", "Makefile", []byte("all:\n\techo hi\n"), Text},
		{"unknown extension, binary", "blob.bin", []byte{0x00, 0x01, 0x02}, None},
		{"empty unknown file", "empty.xyz", nil, None},
		{"utf-8 text with accents", "notes.xyz", []byte("héllo wörld"), Text},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Detect(write(t, tc.file, tc.data))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Detect = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReadTextTruncatesLargeFiles(t *testing.T) {
	big := strings.Repeat("a", MaxTextBytes+100)
	got, err := ReadText(write(t, "big.txt", []byte(big)))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated || len(got.Content) != MaxTextBytes {
		t.Fatalf("truncated=%v len=%d, want true/%d", got.Truncated, len(got.Content), MaxTextBytes)
	}
}

func TestReadTextSmallFileIsNotTruncated(t *testing.T) {
	got, err := ReadText(write(t, "a.json", []byte(`{"ok":true}`)))
	if err != nil {
		t.Fatal(err)
	}
	if got.Truncated || got.Content != `{"ok":true}` || got.Language != "json" {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestReadTextRepairsCutMultibyteCharacter(t *testing.T) {
	// "é" is two bytes; place it so the limit cuts it in half.
	data := []byte(strings.Repeat("a", MaxTextBytes-1) + "é")
	got, err := ReadText(write(t, "cut.txt", data))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated {
		t.Fatal("expected truncation")
	}
	if !strings.HasSuffix(got.Content, "�") {
		t.Error("the half character should have been replaced, not left invalid")
	}
}

func TestReadImageInfo(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 7, 3))); err != nil {
		t.Fatal(err)
	}

	got, ok := ReadImageInfo(write(t, "a.png", buf.Bytes()))
	if !ok || got.Width != 7 || got.Height != 3 {
		t.Errorf("ReadImageInfo = %+v, %v; want 7x3", got, ok)
	}

	if _, ok := ReadImageInfo(write(t, "fake.png", []byte("not an image"))); ok {
		t.Error("a file that is not an image should report ok=false")
	}
}
