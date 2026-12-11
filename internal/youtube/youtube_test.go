package youtube

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseID(t *testing.T) {
	const id = "dQw4w9WgXcQ"
	good := []string{
		id,
		"https://www.youtube.com/watch?v=" + id,
		"https://www.youtube.com/watch?v=" + id + "&t=42s&list=PL1",
		"https://youtu.be/" + id + "?si=abc",
		"youtu.be/" + id,
		"https://m.youtube.com/watch?v=" + id,
		"https://www.youtube.com/shorts/" + id,
		"https://www.youtube.com/embed/" + id,
		"https://www.youtube.com/live/" + id,
		"https://music.youtube.com/watch?v=" + id,
		"  https://www.youtube-nocookie.com/embed/" + id + "  ",
	}
	for _, in := range good {
		if got, ok := ParseID(in); !ok || got != id {
			t.Errorf("ParseID(%q) = %q, %v; want %q", in, got, ok, id)
		}
	}
	bad := []string{
		"", "hello", "https://evil.example/watch?v=" + id, "https://youtube.com.evil.example/watch?v=" + id,
		"https://www.youtube.com/watch?v=short", "https://www.youtube.com/", "javascript:alert(1)",
		"https://www.youtube.com/playlist?list=PL123", "https://youtu.be/" + id + "x",
	}
	for _, in := range bad {
		if got, ok := ParseID(in); ok {
			t.Errorf("ParseID(%q) = %q, want failure", in, got)
		}
	}
}

func fakeServer(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return newClient(srv.URL+"/oembed", srv.URL+"/search", "secret-key")
}

func TestResolveReadsTitleAndBuildsOwnThumbnail(t *testing.T) {
	c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Query().Get("url"), "watch?v=dQw4w9WgXcQ") {
			t.Errorf("unexpected oEmbed query: %s", r.URL.RawQuery)
		}
		w.Write([]byte(`{"title":"Never Gonna","thumbnail_url":"https://evil.example/x.jpg"}`))
	})
	v, err := c.Resolve(context.Background(), "dQw4w9WgXcQ")
	if err != nil || v.Title != "Never Gonna" || v.Thumb != "https://i.ytimg.com/vi/dQw4w9WgXcQ/mqdefault.jpg" {
		t.Fatalf("got %+v (%v); the thumbnail must be built locally, not taken from the answer", v, err)
	}
}

func TestResolveRejectsBadIDWithoutCallingOut(t *testing.T) {
	c := fakeServer(t, func(http.ResponseWriter, *http.Request) { t.Error("must not call the network for a bad id") })
	if _, err := c.Resolve(context.Background(), "../../etc"); !errors.Is(err, ErrBadLink) {
		t.Errorf("got %v, want ErrBadLink", err)
	}
}

func TestSearchNeedsKeyAndFiltersBadIDs(t *testing.T) {
	if _, err := New("").Search(context.Background(), "x"); !errors.Is(err, ErrNoKey) {
		t.Errorf("got %v, want ErrNoKey", err)
	}
	c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "secret-key" || r.URL.Query().Get("q") != "lofi beats" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		w.Write([]byte(`{"items":[
			{"id":{"videoId":"dQw4w9WgXcQ"},"snippet":{"title":"Good"}},
			{"id":{"videoId":"<script>"},"snippet":{"title":"Bad id"}}]}`))
	})
	got, err := c.Search(context.Background(), "lofi beats")
	if err != nil || len(got) != 1 || got[0].Title != "Good" {
		t.Fatalf("got %+v (%v)", got, err)
	}
}

func TestUpstreamFailuresDoNotLeakTheKey(t *testing.T) {
	c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "quota", http.StatusForbidden) })
	_, err := c.Search(context.Background(), "x")
	if !errors.Is(err, ErrUpstream) || strings.Contains(err.Error(), "secret-key") {
		t.Errorf("got %v", err)
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the redirect target must never be contacted")
	}))
	defer target.Close()
	c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) })
	if _, err := c.Resolve(context.Background(), "dQw4w9WgXcQ"); !errors.Is(err, ErrUpstream) {
		t.Errorf("got %v, want ErrUpstream", err)
	}
}
