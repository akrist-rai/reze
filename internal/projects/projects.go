// Package projects finds the git projects inside the shared folder.
//
// A project is any folder that contains a ".git" entry. We never run git:
// the two facts we want (which branch is checked out, and where the project
// came from) are plain text files, so reading them directly is faster, needs
// no git installation, and cannot be tricked into running hooks.
package projects

import (
	"bufio"
	"context"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"shin/internal/safepath"
)

// Limits keep a huge folder from making discovery slow.
const (
	maxDepth        = 5     // how deep below the root a project may sit
	maxFilesPerRepo = 50000 // files counted per project
	maxConfigBytes  = 64 << 10
)

// LangCount says how many files of one language a project has.
type LangCount struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
}

// Project is one git working copy on disk.
type Project struct {
	Name      string      `json:"name"`
	Path      string      `json:"path"`             // slash separated, relative to the shared folder; "" is the folder itself
	Dir       string      `json:"-"`                // absolute path, for the server's own use only
	Branch    string      `json:"branch,omitempty"` // checked-out branch, if any
	Remote    string      `json:"remote,omitempty"` // where it came from, with any password removed
	GitHub    string      `json:"github,omitempty"` // "owner/repo" when the remote is on GitHub
	Files     int         `json:"files"`
	Languages []LangCount `json:"languages"`
}

// Discover walks the shared folder and returns every project, sorted by name.
// It stops descending at a project, so nested repositories (such as vendored
// copies) are not listed separately.
func Discover(ctx context.Context, root *safepath.Root) ([]Project, error) {
	base := root.Dir()
	found := []Project{}

	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir // an unreadable folder is skipped, not fatal
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(base, path)
		if rel == "." {
			rel = ""
		}
		if rel != "" {
			if ShouldSkipDir(d.Name()) || strings.Count(filepath.ToSlash(rel), "/") >= maxDepth {
				return fs.SkipDir
			}
		}
		if _, statErr := os.Lstat(filepath.Join(path, ".git")); statErr != nil {
			return nil // not a project; keep walking
		}
		p := inspect(path)
		p.Path = filepath.ToSlash(rel)
		p.Name = d.Name()
		if rel == "" {
			p.Name = filepath.Base(base)
		}
		found = append(found, p)
		return fs.SkipDir
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(found, func(i, j int) bool { return strings.ToLower(found[i].Name) < strings.ToLower(found[j].Name) })
	return found, nil
}

// inspect reads the git facts and counts the files of one project.
func inspect(dir string) Project {
	p := Project{Dir: dir, Languages: []LangCount{}}
	gitDir := filepath.Join(dir, ".git")
	if info, err := os.Stat(gitDir); err == nil && info.IsDir() { // a ".git" file (worktree) has no config to read
		p.Branch = readBranch(filepath.Join(gitDir, "HEAD"))
		if raw := readOrigin(filepath.Join(gitDir, "config")); raw != "" {
			p.Remote, p.GitHub = ParseRemote(raw)
		}
	}
	p.Files, p.Languages = countLanguages(dir)
	return p
}

func countLanguages(dir string) (int, []LangCount) {
	counts := map[string]int{}
	total := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && ShouldSkipDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		total++
		if lang := Language(filepath.Ext(d.Name())); lang != "" {
			counts[lang]++
		}
		if total >= maxFilesPerRepo {
			return fs.SkipAll
		}
		return nil
	})
	langs := make([]LangCount, 0, len(counts))
	for name, n := range counts {
		langs = append(langs, LangCount{name, n})
	}
	sort.Slice(langs, func(i, j int) bool {
		if langs[i].Files != langs[j].Files {
			return langs[i].Files > langs[j].Files
		}
		return langs[i].Name < langs[j].Name
	})
	return total, langs
}

// readBranch understands "ref: refs/heads/main". A detached HEAD holds a
// commit hash instead, and then there is no branch to show.
func readBranch(headFile string) string {
	data, err := readSmall(headFile)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(data))
	const prefix = "ref: refs/heads/"
	if strings.HasPrefix(line, prefix) {
		return strings.TrimPrefix(line, prefix)
	}
	return ""
}

// readOrigin finds the url of [remote "origin"] in .git/config.
func readOrigin(configFile string) string {
	f, err := os.Open(configFile)
	if err != nil {
		return ""
	}
	defer f.Close()

	inOrigin := false
	scanner := bufio.NewScanner(io.LimitReader(f, maxConfigBytes))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "["):
			inOrigin = line == `[remote "origin"]`
		case inOrigin && strings.HasPrefix(line, "url"):
			if _, value, ok := strings.Cut(line, "="); ok {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

func readSmall(file string) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxConfigBytes))
}

// ParseRemote turns a git remote into something safe to show (host and path,
// no password or token) and, for GitHub, the "owner/repo" name.
//
//	https://ghp_secret@github.com/me/app.git  ->  "github.com/me/app", "me/app"
//	git@github.com:me/app.git                 ->  "github.com/me/app", "me/app"
func ParseRemote(raw string) (display, githubSlug string) {
	raw = strings.TrimSpace(raw)
	var host, path string

	if !strings.Contains(raw, "://") {
		// scp-style: user@host:path
		hostPart, pathPart, ok := strings.Cut(raw, ":")
		if !ok {
			return "", ""
		}
		if _, h, hasUser := strings.Cut(hostPart, "@"); hasUser {
			hostPart = h
		}
		host, path = hostPart, pathPart
	} else {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return "", ""
		}
		host, path = u.Hostname(), u.Path // u.Hostname() has no user info and no port
	}

	host = strings.ToLower(host)
	path = strings.Trim(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	if host == "" || path == "" {
		return "", ""
	}
	display = host + "/" + path
	if host == "github.com" || host == "www.github.com" {
		if parts := strings.Split(path, "/"); len(parts) == 2 && parts[0] != "" && parts[1] != "" {
			githubSlug = parts[0] + "/" + parts[1]
		}
	}
	return display, githubSlug
}
