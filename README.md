# shin

<img width="682" height="1023" alt="5896ac5c5a48a77c81c5ee88796785d2" src="https://github.com/user-attachments/assets/fa10d219-927c-4054-afd2-6801cf386882" />



A small web dashboard, written in Go, for browsing and organizing the files in one folder.
Standard library only: no dependencies to download.

```
go run . -root ~/Downloads        # then open http://127.0.0.1:8080
go test ./...                     # run all tests (add -race for the race detector)
go build -o shin .            # one self-contained binary, UI included
```

Flags: `-root` (folder to share, default `.`) and `-addr` (default `127.0.0.1:8080`).

## What it does

- **Browse** folders as a text list or an image grid; filter by type, sort six ways
- **Preview** files in the browser: images, video, audio, PDF and text (click a file name, then use the arrow keys)
- **Command palette** (Ctrl/Cmd+K): search every file by name and run commands from one box
- **Overview**: file and folder counts, size per category, largest files
- **Previews**: cached JPEG thumbnails (made on demand, so a folder of 7 MB photos loads in kilobytes), a hover preview, and a viewer that renders Markdown, shows CSV as a table, pretty-prints JSON, numbers code lines, and shows image size, type and date
- **Instant search**: an in-memory index of every file name (saved to `.shin/index.gob`, rebuilt in the background) with ranked fuzzy matching, so typing `hldy` finds `holiday.png`
- **Duplicate finder**: scans in the background (size, then first 64 KiB, then full hash on a worker pool), with progress, cancel, and Trash with Undo for each copy
- **Live and keyboard**: the list refreshes itself when files change on disk (even from other programs), shown by a pulsing Live badge. Use J/K to move, Space for Quick Look, R to rename, Delete to trash
- **Big folders**: the server sorts and filters, then sends 200 entries at a time with a cursor; the page loads more as you scroll (a 10,000-file folder lists in about 50 ms)
- **Safety net**: rename, new folder and delete all work, but delete only moves to a trash folder, every change is journaled, and **Undo** (status bar button, `Ctrl K` > Undo, or the History dialog) reverses it. `-readonly` turns every edit off
- **Organize**: preview, then move loose files into `Images/`, `Documents/`, `Code/`... Nothing is deleted or overwritten (name clashes become `name (1).ext`)
- **Start page** (Home): a web search box (plain text searches Google; `yt lofi`, `gh golang`, `maps tokyo`... use shortcuts you can edit under Menu > Shortcuts), quick links, your folders, recently changed files, and a **watch-later** list with YouTube's official embedded player. The same shortcuts work in Ctrl+K. Settings live in `.shin/settings.json`
- **Projects**: every git project inside the folder (found by reading `.git/HEAD` and `.git/config`; git is never run), joined with your GitHub repositories when you save your user name. Each card says `on disk`, `not cloned` or `local only`. Set `SHIN_GITHUB_TOKEN` to include private repositories; the token stays on the server
- **Insight (machine learning on your own code)**: the project a file belongs to is a free label, so no hand-labelled data is needed. It finds the words that set each project apart, which projects resemble each other, and trains three models to guess a file's project, testing them on files held out from training and comparing against an "always guess the biggest project" baseline. The viewer's **Similar files** button finds related files in any project. Pure Go standard library; on Go's own standard library packages the models score about 90% to 97% against a 24% to 39% baseline
- Light and dark mode, full-screen menu, works on a phone

## How the code is laid out

```
main.go                      start-up, flags, graceful shutdown
internal/
  safepath/   the security boundary: keeps every path inside the shared folder
  category/   file extension -> category (smallest package, read it first)
  browse/     read-only: List, Summarize, Search
  index/      the search index and the saved hash cache
  dupes/      finds identical files (size, prefix hash, full hash)
  jobs/       runs long tasks in the background with progress and cancel
  watch/      tells the browser when a folder changes (polling + a hub)
  thumb/      makes and caches small JPEG previews
  ops/        rename, new folder, trash and the undo journal
  preview/    what kind of file is this, and the first part of a text file
  organize/   BuildPlan (dry run) and Apply (moves files)
  server/     HTTP routes, handlers, middleware
web/
  web.go      embeds the front end into the binary
  static/     index.html, style.css and js/ (one small module per job)
```

Dependencies point one way: `server` -> `browse`/`organize` -> `category`/`safepath`.
The lower packages know nothing about HTTP, so they are easy to test and reuse.

## Suggested reading order (and the Go idea each file teaches)

1. `category/category.go`: named types, constants, maps, the comma-ok idiom
2. `category/category_test.go`: table-driven tests
3. `safepath/safepath.go`: sentinel errors, `errors.Is`, wrapping with `%w`, why security checks live in one place
4. `browse/browse.go`: structs and JSON tags, `sort.Slice`, `context.Context`, callbacks (`walk` + `visit`). Then `browse/page.go`: keyset cursors, `sort.Search`, a map of comparison functions, natural number-aware name order, and a benchmark
5. `organize/organize.go`: two-step "plan then apply" design, `os.Rename`, never overwriting
6. `server/middleware.go`: functions as values, embedding (`statusRecorder`), `defer` + `recover`
7. `server/handlers.go`: Go 1.22 routing patterns, mapping errors to HTTP status codes
8. `ops/`: append-only journal, undo by replaying moves backwards, errors checked with `errors.Is`, a mutex around changes. Then `safepath`'s `FuzzResolve` (`go test ./internal/safepath -fuzz=FuzzResolve -fuzztime=30s`)
9. `index/index.go`: an RWMutex-guarded snapshot, scoring names, `encoding/gob`, atomic save. `server/indexing.go`: `time.AfterFunc` as a debounce
10. `dupes/dupes.go` and `jobs/jobs.go`: a worker pool (`sync.WaitGroup`, a jobs channel), a context-aware `io.Reader`, tasks as function values
11. `watch/watch.go` and `server/events.go`: goroutines, `context`, a hub guarded by a mutex, buffered channels that coalesce signals, Server-Sent Events with `http.ResponseController`
12. `thumb/thumb.go`: a channel as a counting semaphore, a content-addressed cache, atomic write-then-rename, ETag and `http.ServeContent`
13. `preview/preview.go`: `io.LimitReader`, bounded reads, sniffing content instead of trusting names, and `image.DecodeConfig` with blank imports (header-only reads)
   Front end: `web/static/js/markdown.js`, `csv.js` and `peek.js` build DOM nodes instead of HTML strings, so file contents can never run as code
14. `settings/settings.go` and `youtube/youtube.go`: validating untrusted input once, atomic JSON saves, an HTTP client with fixed hosts, no redirects, a timeout and a size limit. Front end: `shortcuts.js` (pure functions, tested with `node --test web/static/js/shortcuts.test.mjs`), `prefs.js`, `home.js`, `watch.js`
15. `projects/`, `github/`: reading plain files instead of running a tool, URL parsing that strips secrets, a fixed-host client with caching and a fake server in tests
16. `insight/`, in the order `doc.go`, `tokens.go`, `vectors.go` (TF-IDF), `classify.go` (centroids, an inverted index, k-nearest neighbours), `mlp.go` (a neural network with back-propagation written out), `eval.go`, `analyze.go`. `TestMLPGradientMatchesNumericalGradient` checks the calculus against the definition of a gradient
17. `main.go`: goroutines, channels, `select`, graceful shutdown
18. `web/web.go`: `go:embed`
19. `web/static/js/main.js`, then each module it imports (front end; each file has one job)

## Design choices worth noticing

- **One job per package**, and `main` only wires things together.
- **Errors are values**: lower layers return them with context; only `server.fail` decides the HTTP status, and it never leaks internal paths.
- **The client is not trusted**: `apply` takes only a folder name and rebuilds the plan on the server.
- **Safe by default**: listens on localhost only, rejects foreign `Host` headers (DNS rebinding), serves user files with a `sandbox` CSP, and the UI never uses `innerHTML`, so a file named `<script>...` is just text.

## Google, YouTube and the web

Google and YouTube forbid being shown inside other pages (`X-Frame-Options` / `frame-ancestors`), and shin does not work around that: it will not proxy them or strip their headers. What it does instead:

- web shortcuts that open the real site in a new tab,
- YouTube's own embed (`youtube-nocookie.com`) for watch-later videos; paste links, no account needed,
- optional YouTube search inside shin: start with `SHIN_YOUTUBE_KEY=<your YouTube Data API key>`. The key stays on the server and is never sent to the browser,
- a desktop wrapper (planned) is the honest way to embed whole sites.

The page's Content-Security-Policy allows only itself plus `i.ytimg.com` images and the YouTube embed frame; inline scripts are blocked. Videos and thumbnails need internet access; the file features do not.

## Ideas for the "make it complex later" round

Rename / new folder / trash instead of delete, undo for organize (keep the report), duplicate finder (hash files with a worker pool), file watching with `fsnotify`, thumbnails, authentication so it can listen beyond localhost, config file, SQLite index for instant search.
