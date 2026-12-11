// Package youtube talks to YouTube on the user's behalf, in the few ways
// YouTube allows:
//
//   - ParseID understands the many shapes of a YouTube link.
//   - Resolve looks up a video's title through YouTube's public oEmbed
//     service. No account or key is needed.
//   - Search uses the official Data API. It needs the user's own API key.
//
// Because the server makes these requests, the package is deliberately rigid:
// it can only ever contact two fixed hosts, never follows redirects to other
// hosts, limits how much it reads, and times out. Otherwise a crafted "video
// link" could be used to make the server fetch internal addresses (an SSRF
// attack).
package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Errors the server maps to HTTP statuses.
var (
	ErrBadLink  = errors.New("that is not a YouTube video link")
	ErrNoKey    = errors.New("YouTube search is not set up: start shin with the SHIN_YOUTUBE_KEY environment variable")
	ErrUpstream = errors.New("could not reach YouTube")
)

// Video is what the start page shows for one video.
type Video struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Thumb string `json:"thumb"`
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// ParseID extracts the 11-character video id from a link or a bare id.
// It accepts youtube.com/watch?v=, youtu.be/, /shorts/, /embed/ and /live/.
func ParseID(input string) (string, bool) {
	input = strings.TrimSpace(input)
	if idPattern.MatchString(input) {
		return input, true
	}
	if !strings.Contains(input, "://") {
		input = "https://" + input // allow "youtu.be/abc..." without a scheme
	}
	u, err := url.Parse(input)
	if err != nil {
		return "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	host = strings.TrimPrefix(host, "m.")

	var candidate string
	switch host {
	case "youtu.be":
		candidate = strings.TrimPrefix(u.Path, "/")
	case "youtube.com", "music.youtube.com", "youtube-nocookie.com":
		if v := u.Query().Get("v"); v != "" {
			candidate = v
		} else if parts := strings.Split(strings.Trim(u.Path, "/"), "/"); len(parts) == 2 &&
			(parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live" || parts[0] == "v") {
			candidate = parts[1]
		}
	default:
		return "", false
	}
	if idPattern.MatchString(candidate) {
		return candidate, true
	}
	return "", false
}

// ThumbURL is the address of a video's thumbnail. We build it ourselves
// rather than trusting an address from the network.
func ThumbURL(id string) string { return "https://i.ytimg.com/vi/" + id + "/mqdefault.jpg" }

// Client makes the two kinds of request. The base addresses are fields only
// so tests can point them at a fake server; New fixes them to YouTube.
type Client struct {
	http      *http.Client
	oembedURL string
	searchURL string
	apiKey    string
}

const maxResponseBytes = 1 << 20 // 1 MiB is far more than either answer needs

// New returns a Client. apiKey may be empty; then only Resolve works.
func New(apiKey string) *Client {
	return newClient("https://www.youtube.com/oembed", "https://www.googleapis.com/youtube/v3/search", apiKey)
}

func newClient(oembedURL, searchURL, apiKey string) *Client {
	return &Client{
		oembedURL: oembedURL, searchURL: searchURL, apiKey: apiKey,
		http: &http.Client{
			Timeout: 8 * time.Second,
			// Never follow a redirect: the answer must come from the host we chose.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// HasKey reports whether search is available.
func (c *Client) HasKey() bool { return c.apiKey != "" }

// Resolve returns the title of the video with the given id.
func (c *Client) Resolve(ctx context.Context, id string) (Video, error) {
	if !idPattern.MatchString(id) {
		return Video{}, ErrBadLink
	}
	q := url.Values{"url": {"https://www.youtube.com/watch?v=" + id}, "format": {"json"}}
	var out struct {
		Title string `json:"title"`
	}
	if err := c.getJSON(ctx, c.oembedURL+"?"+q.Encode(), &out); err != nil {
		return Video{}, err
	}
	return Video{ID: id, Title: out.Title, Thumb: ThumbURL(id)}, nil
}

// Search finds videos matching query through the Data API (up to 8 results).
func (c *Client) Search(ctx context.Context, query string) ([]Video, error) {
	if !c.HasKey() {
		return nil, ErrNoKey
	}
	q := url.Values{"part": {"snippet"}, "type": {"video"}, "maxResults": {"8"}, "q": {query}, "key": {c.apiKey}}
	var out struct {
		Items []struct {
			ID struct {
				VideoID string `json:"videoId"`
			} `json:"id"`
			Snippet struct {
				Title string `json:"title"`
			} `json:"snippet"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, c.searchURL+"?"+q.Encode(), &out); err != nil {
		return nil, err
	}
	videos := []Video{}
	for _, item := range out.Items {
		if idPattern.MatchString(item.ID.VideoID) { // trust nothing from the network
			videos = append(videos, Video{ID: item.ID.VideoID, Title: item.Snippet.Title, Thumb: ThumbURL(item.ID.VideoID)})
		}
	}
	return videos, nil
}

func (c *Client) getJSON(ctx context.Context, target string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w", ErrUpstream) // the real error may contain the API key, so it is dropped
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w (status %d)", ErrUpstream, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(dst); err != nil {
		return fmt.Errorf("%w: unreadable answer", ErrUpstream)
	}
	return nil
}
