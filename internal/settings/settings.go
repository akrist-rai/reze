// Package settings stores shin's personal settings: quick links, web search
// shortcuts and the watch-later list. They live in one small JSON file inside
// the reserved data folder, so they survive restarts and travel with the shared
// folder.
//
// Everything that comes from the browser is validated before it is saved.
// A link is later turned into a clickable <a href>, so a "javascript:" URL
// must never get in.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"shin/internal/github"
)

// ErrInvalid is wrapped by every validation failure, so the server can answer 400.
var ErrInvalid = errors.New("invalid settings")

// Limits keep the file small and the page fast.
const (
	maxLinks     = 60
	maxShortcuts = 60
	maxVideos    = 200
	maxURLLength = 2048
)

// Link is a bookmark on the start page.
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Video is one entry in the watch-later list.
type Video struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Thumb string `json:"thumb"`
}

// Settings is everything we save.
type Settings struct {
	QuickLinks []Link            `json:"quickLinks"`
	Shortcuts  map[string]string `json:"shortcuts"` // prefix -> URL template, "%s" is replaced by the search text
	WatchLater []Video           `json:"watchLater"`
	GitHub     string            `json:"github"` // your GitHub user name; empty means not set
}

// Defaults is what a new installation starts with.
func Defaults() Settings {
	return Settings{
		QuickLinks: []Link{
			{Title: "Gmail", URL: "https://mail.google.com"},
			{Title: "Calendar", URL: "https://calendar.google.com"},
			{Title: "Drive", URL: "https://drive.google.com"},
			{Title: "GitHub", URL: "https://github.com"},
		},
		Shortcuts: map[string]string{
			"g":    "https://www.google.com/search?q=%s",
			"yt":   "https://www.youtube.com/results?search_query=%s",
			"gh":   "https://github.com/search?q=%s",
			"maps": "https://www.google.com/maps/search/%s",
			"w":    "https://en.wikipedia.org/w/index.php?search=%s",
			"so":   "https://stackoverflow.com/search?q=%s",
		},
		WatchLater: []Video{},
	}
}

// Store reads and writes the settings file.
type Store struct {
	mu   sync.Mutex
	file string
}

// New returns a Store backed by file.
func New(file string) *Store { return &Store{file: file} }

// Load returns the saved settings, or the defaults if nothing was saved yet.
func (s *Store) Load() (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("read settings: %w", err)
	}
	var out Settings
	if err := json.Unmarshal(data, &out); err != nil {
		return Settings{}, fmt.Errorf("settings file is damaged: %w", err)
	}
	return normalize(out), nil
}

// Save validates and stores new settings. The file is replaced atomically.
func (s *Store) Save(in Settings) (Settings, error) {
	in = normalize(in)
	if err := Validate(in); err != nil {
		return Settings{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return Settings{}, err
	}
	if err := os.MkdirAll(filepath.Dir(s.file), 0o755); err != nil {
		return Settings{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.file), "tmp-*.json")
	if err != nil {
		return Settings{}, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return Settings{}, err
	}
	if err := tmp.Close(); err != nil {
		return Settings{}, err
	}
	return in, os.Rename(tmp.Name(), s.file)
}

// normalize replaces nil slices and maps with empty ones, so JSON always
// contains [] and {} rather than null and the browser never meets a null.
func normalize(s Settings) Settings {
	if s.QuickLinks == nil {
		s.QuickLinks = []Link{}
	}
	if s.Shortcuts == nil {
		s.Shortcuts = map[string]string{}
	}
	if s.WatchLater == nil {
		s.WatchLater = []Video{}
	}
	return s
}

var (
	prefixPattern  = regexp.MustCompile(`^[a-z0-9]{1,10}$`)
	videoIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
)

// Validate checks every field. It is exported so tests (and callers that
// build settings in code) can use it directly.
func Validate(s Settings) error {
	if len(s.QuickLinks) > maxLinks || len(s.Shortcuts) > maxShortcuts || len(s.WatchLater) > maxVideos {
		return fmt.Errorf("%w: too many entries", ErrInvalid)
	}
	if s.GitHub != "" && !github.ValidUser(s.GitHub) {
		return fmt.Errorf("%w: %q is not a valid GitHub username", ErrInvalid, s.GitHub)
	}
	for _, l := range s.QuickLinks {
		if strings.TrimSpace(l.Title) == "" || len(l.Title) > 80 {
			return fmt.Errorf("%w: a link needs a title of up to 80 characters", ErrInvalid)
		}
		if err := checkWebURL(l.URL); err != nil {
			return err
		}
	}
	for prefix, template := range s.Shortcuts {
		if !prefixPattern.MatchString(prefix) {
			return fmt.Errorf("%w: shortcut %q must be 1 to 10 lowercase letters or digits", ErrInvalid, prefix)
		}
		if strings.Count(template, "%s") != 1 {
			return fmt.Errorf("%w: shortcut %q must contain %%s exactly once", ErrInvalid, prefix)
		}
		if err := checkWebURL(strings.Replace(template, "%s", "x", 1)); err != nil {
			return err
		}
	}
	for _, v := range s.WatchLater {
		if !videoIDPattern.MatchString(v.ID) {
			return fmt.Errorf("%w: %q is not a YouTube video id", ErrInvalid, v.ID)
		}
		if len(v.Title) > 200 {
			return fmt.Errorf("%w: a video title is too long", ErrInvalid)
		}
		if v.Thumb != "" && !strings.HasPrefix(v.Thumb, "https://i.ytimg.com/vi/") {
			return fmt.Errorf("%w: unexpected thumbnail address", ErrInvalid)
		}
	}
	return nil
}

// checkWebURL accepts only absolute http(s) URLs. This is the line that keeps
// "javascript:..." and "data:..." links out of the page.
func checkWebURL(raw string) error {
	if len(raw) > maxURLLength {
		return fmt.Errorf("%w: a web address is too long", ErrInvalid)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: %q is not an http or https address", ErrInvalid, raw)
	}
	return nil
}
