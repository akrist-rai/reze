package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "data", "settings.json"))
}

func TestLoadWithoutFileGivesDefaults(t *testing.T) {
	got, err := newStore(t).Load()
	if err != nil || len(got.QuickLinks) == 0 || got.Shortcuts["g"] == "" {
		t.Fatalf("defaults expected, got %+v (%v)", got, err)
	}
}

func TestSaveThenLoadRoundTrip(t *testing.T) {
	s := newStore(t)
	in := Settings{
		QuickLinks: []Link{{Title: "Docs", URL: "https://go.dev/doc"}},
		Shortcuts:  map[string]string{"d": "https://duckduckgo.com/?q=%s"},
		WatchLater: []Video{{ID: "dQw4w9WgXcQ", Title: "t", Thumb: "https://i.ytimg.com/vi/dQw4w9WgXcQ/mqdefault.jpg"}},
	}
	if _, err := s.Save(in); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || got.QuickLinks[0].URL != "https://go.dev/doc" || got.WatchLater[0].ID != "dQw4w9WgXcQ" {
		t.Fatalf("round trip failed: %+v (%v)", got, err)
	}
}

func TestValidationRejectsDangerousAndMalformedInput(t *testing.T) {
	bad := map[string]Settings{
		"javascript link":     {QuickLinks: []Link{{Title: "x", URL: "javascript:alert(1)"}}},
		"data link":           {QuickLinks: []Link{{Title: "x", URL: "data:text/html,hi"}}},
		"relative link":       {QuickLinks: []Link{{Title: "x", URL: "/etc/passwd"}}},
		"empty title":         {QuickLinks: []Link{{Title: " ", URL: "https://a.com"}}},
		"shortcut no %s":      {Shortcuts: map[string]string{"x": "https://a.com/?q="}},
		"shortcut two %s":     {Shortcuts: map[string]string{"x": "https://a.com/?q=%s&r=%s"}},
		"shortcut bad prefix": {Shortcuts: map[string]string{"Bad Prefix": "https://a.com/?q=%s"}},
		"shortcut js":         {Shortcuts: map[string]string{"x": "javascript:%s"}},
		"bad video id":        {WatchLater: []Video{{ID: "short"}}},
		"foreign thumbnail":   {WatchLater: []Video{{ID: "dQw4w9WgXcQ", Thumb: "https://evil.example/x.jpg"}}},
		"too long url":        {QuickLinks: []Link{{Title: "x", URL: "https://a.com/" + strings.Repeat("a", 3000)}}},
	}
	for name, in := range bad {
		if err := Validate(normalize(in)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
}

func TestSaveNeverWritesInvalidData(t *testing.T) {
	s := newStore(t)
	if _, err := s.Save(Settings{QuickLinks: []Link{{Title: "x", URL: "javascript:1"}}}); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := os.Stat(s.file); !os.IsNotExist(err) {
		t.Error("an invalid save must not create the file")
	}
}

func TestNilCollectionsBecomeEmptyNotNull(t *testing.T) {
	s := newStore(t)
	saved, _ := s.Save(Settings{})
	if saved.QuickLinks == nil || saved.Shortcuts == nil || saved.WatchLater == nil {
		t.Error("collections must be non-nil so JSON has [] and {}")
	}
}
