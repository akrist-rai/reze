package server

import (
	"net"
	"net/http"
	"strings"
	"time"
)

// A middleware wraps a handler to add behaviour before and/or after it,
// without the handler knowing. It is just a function from handler to handler.
type middleware func(http.Handler) http.Handler

// chain applies middleware so that the first one listed is outermost.
func chain(h http.Handler, mws ...middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// statusRecorder remembers the status code a handler wrote so we can log it.
// Embedding http.ResponseWriter gives it all of that interface's methods for
// free; we only override WriteHeader.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.NewResponseController reach the real ResponseWriter
// underneath. Without it, wrapping the writer here would hide its Flush
// method, and streaming responses (live updates) could not send anything.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests writes one line per request: method, URL, status, duration.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		s.log.Info("request",
			"method", r.Method,
			"url", r.URL.RequestURI(),
			"status", rec.status,
			"took", time.Since(start).Round(time.Microsecond),
		)
	})
}

// recoverPanics turns a panic inside a handler into a 500 response instead of
// a dropped connection. The server keeps running.
func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic in handler", "panic", v, "url", r.URL.Path)
				writeJSON(w, http.StatusInternalServerError, errorBody{"internal error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// localHostOnly rejects requests whose Host header is not a loopback name.
//
// Why: a malicious website can trick your browser into sending requests to
// 127.0.0.1 using its own domain name (a "DNS rebinding" attack). Those
// requests carry the attacker's domain in the Host header, so refusing
// anything but localhost shuts that door.
func (s *Server) localHostOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host // no port present
		}
		switch host {
		case "localhost", "127.0.0.1", "::1", "[::1]":
			next.ServeHTTP(w, r)
		default:
			writeJSON(w, http.StatusForbidden, errorBody{"only localhost may use this dashboard"})
		}
	})
}

// contentSecurityPolicy tells the browser what the dashboard page may load.
// Everything must come from shin itself, with two exceptions that the start
// page needs: YouTube thumbnails and YouTube's embedded player. With this in
// place, even a bug that let someone inject a <script> into the page could not
// run it, because inline and foreign scripts are refused.
const contentSecurityPolicy = "default-src 'self'; " +
	"img-src 'self' data: https://i.ytimg.com; " +
	"frame-src 'self' https://www.youtube-nocookie.com; " +
	"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// securityHeaders adds browser protections to every response.
// File downloads under /files/ set their own, stricter policy (see handleFile),
// and PDFs from there are shown in an iframe, so they are left out here.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin") // YouTube's player wants to know who embeds it
		if !strings.HasPrefix(r.URL.Path, "/files/") {
			h.Set("Content-Security-Policy", contentSecurityPolicy)
			h.Set("X-Frame-Options", "DENY")
		}
		next.ServeHTTP(w, r)
	})
}
