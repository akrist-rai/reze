// Package github lists your repositories through GitHub's public API.
//
// Like the youtube package it is deliberately rigid, because the server makes
// the request on the browser's behalf: one fixed host, no redirects, a
// timeout, and a size limit. The optional token (SHIN_GITHUB_TOKEN) is sent
// only to that host and never leaves the server.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"
)

// Errors the server maps to HTTP statuses.
var (
	ErrBadUser     = errors.New("that is not a valid GitHub username")
	ErrNotFound    = errors.New("GitHub does not know that user")
	ErrRateLimited = errors.New("GitHub rate limit reached: set SHIN_GITHUB_TOKEN to raise it, or try again later")
	ErrUpstream    = errors.New("could not reach GitHub")
)

// Repo is what the start page shows for one repository.
type Repo struct {
	Name        string    `json:"name"`
	FullName    string    `json:"fullName"` // "owner/repo"
	Description string    `json:"description"`
	Language    string    `json:"language"`
	Stars       int       `json:"stars"`
	Forks       int       `json:"forks"`
	Pushed      time.Time `json:"pushed"`
	URL         string    `json:"url"`
	Fork        bool      `json:"fork"`
	Private     bool      `json:"private"`
	Archived    bool      `json:"archived"`
}

var userPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

// ValidUser reports whether name could be a GitHub username.
func ValidUser(name string) bool { return userPattern.MatchString(name) }

const (
	maxResponseBytes = 4 << 20 // one page of 100 repositories is well under this
	perPage          = 100
	maxPages         = 3 // up to 300 repositories
	cacheFor         = 10 * time.Minute
)

type cached struct {
	at    time.Time
	repos []Repo
}

// Client lists repositories. The base address is a field only so tests can
// point it at a fake server; New fixes it to GitHub.
type Client struct {
	http    *http.Client
	baseURL string
	token   string

	mu    sync.Mutex
	cache map[string]cached // by user name
}

// New returns a Client. token may be empty (public repositories only).
func New(token string) *Client { return newClient("https://api.github.com", token) }

// NewWithBaseURL points a Client at another server. It exists for tests that
// use a fake GitHub; the real program always uses New.
func NewWithBaseURL(baseURL, token string) *Client { return newClient(baseURL, token) }

func newClient(baseURL, token string) *Client {
	return &Client{
		baseURL: baseURL, token: token, cache: map[string]cached{},
		http: &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Repos lists the user's repositories, most recently pushed first. With a
// token, private repositories you own are included. Answers are cached for a
// few minutes so reloading the page does not burn GitHub's request allowance.
func (c *Client) Repos(ctx context.Context, user string) ([]Repo, error) {
	if !ValidUser(user) {
		return nil, ErrBadUser
	}
	c.mu.Lock()
	hit, ok := c.cache[user]
	c.mu.Unlock()
	if ok && time.Since(hit.at) < cacheFor {
		return hit.repos, nil
	}

	repos := []Repo{}
	for page := 1; page <= maxPages; page++ {
		batch, err := c.page(ctx, user, page)
		if err != nil {
			return nil, err
		}
		repos = append(repos, batch...)
		if len(batch) < perPage {
			break
		}
	}

	c.mu.Lock()
	c.cache[user] = cached{at: time.Now(), repos: repos}
	c.mu.Unlock()
	return repos, nil
}

func (c *Client) page(ctx context.Context, user string, page int) ([]Repo, error) {
	q := url.Values{"per_page": {fmt.Sprint(perPage)}, "page": {fmt.Sprint(page)}, "sort": {"pushed"}}
	endpoint := c.baseURL + "/users/" + url.PathEscape(user) + "/repos"
	if c.token != "" {
		// The signed-in endpoint is the only one that includes private repositories.
		endpoint = c.baseURL + "/user/repos"
		q.Set("affiliation", "owner")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "shin")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, ErrUpstream // the real error could mention the token's header, so it is dropped
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests,
		resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return nil, ErrRateLimited
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w (status %d)", ErrUpstream, resp.StatusCode)
	}

	var raw []struct {
		Name        string    `json:"name"`
		FullName    string    `json:"full_name"`
		Description *string   `json:"description"`
		Language    *string   `json:"language"`
		Stars       int       `json:"stargazers_count"`
		Forks       int       `json:"forks_count"`
		PushedAt    time.Time `json:"pushed_at"`
		HTMLURL     string    `json:"html_url"`
		Fork        bool      `json:"fork"`
		Private     bool      `json:"private"`
		Archived    bool      `json:"archived"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("%w: unreadable answer", ErrUpstream)
	}

	repos := make([]Repo, 0, len(raw))
	for _, r := range raw {
		repo := Repo{Name: r.Name, FullName: r.FullName, Stars: r.Stars, Forks: r.Forks, Pushed: r.PushedAt,
			URL: r.HTMLURL, Fork: r.Fork, Private: r.Private, Archived: r.Archived}
		if r.Description != nil {
			repo.Description = *r.Description
		}
		if r.Language != nil {
			repo.Language = *r.Language
		}
		repos = append(repos, repo)
	}
	return repos, nil
}
