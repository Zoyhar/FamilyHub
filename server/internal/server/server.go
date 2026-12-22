// Package server assembles the HTTP handler: API, authentication, embedded web UI and middleware.
package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Zoyhar/FamilyHub/server/internal/api"
	"github.com/Zoyhar/FamilyHub/server/internal/auth"
	"github.com/Zoyhar/FamilyHub/server/internal/media"
	"github.com/Zoyhar/FamilyHub/server/internal/places"
	"github.com/Zoyhar/FamilyHub/server/internal/store"
	"github.com/Zoyhar/FamilyHub/server/internal/webui"
)

const (
	apiBase      = "/api/v1"
	healthPath   = apiBase + "/healthz"
	maxBodyBytes = 1 << 20
	// A photo upload carries a 4 MB image and its thumbnail; phones on a weak signal need time to send it.
	maxUploadBytes    = 5 << 20
	uploadReadTimeout = 3 * time.Minute
)

type Options struct {
	Version       string
	Logger        *slog.Logger
	Store         *store.Store
	Media         *media.Dir
	Places        places.Provider // nil: no address search
	Notifier      api.Notifier
	Authenticator auth.Authenticator
	WebUI         fs.FS
}

func New(o Options) http.Handler {
	writeErr := func(w http.ResponseWriter, r *http.Request, err error) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "request body is too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	}

	strict := api.NewStrictHandlerWithOptions(api.NewServer(o.Store, o.Media, o.Places, o.Notifier, o.Version), nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: writeErr,
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeDomainError(o.Logger, w, r, err)
		},
	})

	apiMux := http.NewServeMux()
	api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		BaseURL:          apiBase,
		BaseRouter:       apiMux,
		ErrorHandlerFunc: writeErr,
	})
	apiMux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})

	mux := http.NewServeMux()
	mux.Handle("/api/", sameOrigin(limitBody(authenticate(o, apiMux))))
	mux.Handle("/", webui.Handler(o.WebUI))

	return logRequests(o.Logger, securityHeaders(mux))
}

func authenticate(o Options, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == healthPath {
			next.ServeHTTP(w, r)
			return
		}
		identity, err := o.Authenticator.Authenticate(r)
		if err != nil {
			o.Logger.DebugContext(r.Context(), "authentication failed", "err", err)
			writeError(w, http.StatusUnauthorized, "unauthenticated", "a valid Cloudflare Access identity is required")
			return
		}
		user, err := o.Store.SignIn(r.Context(), identity.Email)
		if errors.Is(err, store.ErrNotInvited) {
			writeError(w, http.StatusForbidden, "not_invited", "no invitation found for "+identity.Email)
			return
		}
		if err != nil {
			o.Logger.ErrorContext(r.Context(), "load user", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		next.ServeHTTP(w, r.WithContext(api.ContextWithUser(r.Context(), user)))
	})
}

// sameOrigin rejects cross-site state-changing requests; Access cookies would otherwise ride along.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			writeError(w, http.StatusForbidden, "cross_origin", "cross-origin request rejected")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			if u, err := url.Parse(origin); err != nil || u.Host != r.Host {
				writeError(w, http.StatusForbidden, "cross_origin", "cross-origin request rejected")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(maxBodyBytes)
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, apiBase+"/photos/") {
			limit = maxUploadBytes
			// Not every ResponseWriter supports deadlines (httptest's does not); the server default then applies.
			rc := http.NewResponseController(w)
			_ = rc.SetReadDeadline(time.Now().Add(uploadReadTimeout))
			// Counted from the start of the request too: without it a slow upload succeeds but is never answered.
			_ = rc.SetWriteDeadline(time.Now().Add(uploadReadTimeout + 30*time.Second))
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		// The page's own CSP comes from a <meta> tag with script hashes; frame-ancestors only works as a header.
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(self)")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the connection, e.g. to extend read deadlines.
func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if r.URL.Path == healthPath {
			return
		}
		logger.LogAttrs(r.Context(), slog.LevelInfo, "http",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.Duration("duration", time.Since(start)),
		)
	})
}

// writeDomainError maps store and API errors to HTTP statuses; anything unknown is a 500.
func writeDomainError(logger *slog.Logger, w http.ResponseWriter, r *http.Request, err error) {
	var conflictErr *store.ConflictError
	var invalidErr *store.InvalidError
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxErr):
		writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "request body is too large")
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, store.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", "not allowed")
	case errors.Is(err, api.ErrUnauthenticated):
		writeError(w, http.StatusUnauthorized, "unauthenticated", "a valid Cloudflare Access identity is required")
	case errors.As(err, &conflictErr):
		writeError(w, http.StatusConflict, conflictErr.Code, conflictErr.Message)
	case errors.As(err, &invalidErr):
		writeError(w, http.StatusBadRequest, "invalid_request", invalidErr.Message)
	case errors.Is(err, places.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, "too_many_requests", "too many requests, try again in a minute")
	case errors.Is(err, places.ErrUnavailable):
		logger.WarnContext(r.Context(), "address search failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "places_unavailable", "address search is unavailable")
	default:
		logger.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.Error{Code: code, Message: message})
}
