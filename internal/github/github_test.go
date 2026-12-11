package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const sample = `[{"name":"app","full_name":"me/app","description":null,"language":"Go","stargazers_count":3,
"forks_count":1,"pushed_at":"2026-01-02T03:04:05Z","html_url":"https://github.com/me/app","fork":false,"private":false,"archived":false}]`

func TestReposParsesAndCaches(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/users/me/repos" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("no token was set, but an Authorization header was sent")
		}
		fmt.Fprint(w, sample)
	}))
	defer srv.Close()

	c := newClient(srv.URL, "")
	for i := 0; i < 2; i++ {
		repos, err := c.Repos(context.Background(), "me")
		if err != nil {
			t.Fatal(err)
		}
		if len(repos) != 1 || repos[0].FullName != "me/app" || repos[0].Language != "Go" || repos[0].Description != "" || repos[0].Stars != 3 {
			t.Fatalf("repos = %+v", repos)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("server was called %d times, want 1 (second answer should come from the cache)", calls.Load())
	}
}

func TestTokenUsesSignedInEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/repos" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("path = %s, auth = %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, "[]")
	}))
	defer srv.Close()
	if _, err := newClient(srv.URL, "secret").Repos(context.Background(), "me"); err != nil {
		t.Fatal(err)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		header map[string]string
		want   error
	}{
		{"not found", 404, nil, ErrNotFound},
		{"rate limited", 403, map[string]string{"X-RateLimit-Remaining": "0"}, ErrRateLimited},
		{"too many", 429, nil, ErrRateLimited},
		{"server error", 500, nil, ErrUpstream},
		{"redirect is refused", 302, map[string]string{"Location": "http://169.254.169.254/"}, ErrUpstream},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for k, v := range tc.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			_, err := newClient(srv.URL, "").Repos(context.Background(), "me")
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestBadUserNeverReachesTheNetwork(t *testing.T) {
	c := newClient("http://127.0.0.1:1", "") // nothing listens here
	for _, user := range []string{"", "-bad", "a/b", "../x", strings.Repeat("a", 40)} {
		if _, err := c.Repos(context.Background(), user); !errors.Is(err, ErrBadUser) {
			t.Errorf("user %q: err = %v, want ErrBadUser", user, err)
		}
	}
}

func TestErrorDoesNotLeakToken(t *testing.T) {
	c := newClient("http://127.0.0.1:1", "ghp_TOPSECRET")
	_, err := c.Repos(context.Background(), "me")
	if err == nil || strings.Contains(err.Error(), "TOPSECRET") {
		t.Errorf("err = %v", err)
	}
}
