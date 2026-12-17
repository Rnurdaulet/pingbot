// Package api serves the HTTP side of pingbot: /healthz, the token-guarded
// /api/stats, and (unless server.ui is false) the web interface with its
// JSON API under /api/v1 and the optional public status page.
//
// All URLs the UI uses are relative, so pingbot works at the root of a
// host or under a path prefix that a reverse proxy strips.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/config"
	"github.com/Rnurdaulet/pingbot/internal/monitor"
	"github.com/Rnurdaulet/pingbot/internal/report"
	"github.com/Rnurdaulet/pingbot/internal/state"
	"github.com/Rnurdaulet/pingbot/internal/store"
)

type Options struct {
	Addr       string
	APIToken   string
	UI         bool
	TrustProxy bool
	Version    string
	Config     *config.Config
	// Telegram is the alert channel: health for the UI, chat changes and
	// test messages. Nil in tests.
	Telegram Telegram
}

type Server struct {
	opts Options
	srv  *http.Server
	db   *store.Store
	mon  *monitor.Monitor
	mgr  *state.Manager

	cookieName string
	limit      *limiter

	setupMu    sync.Mutex
	setupToken string // set while no user exists

	publicMu    sync.Mutex
	publicCache []byte
	publicAt    time.Time
}

func NewServer(opts Options, db *store.Store, mon *monitor.Monitor, mgr *state.Manager) *Server {
	s := &Server{opts: opts, db: db, mon: mon, mgr: mgr, limit: newLimiter(loginMaxFails, loginWindow)}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/stats", s.requireToken(s.handleStats))
	// Push monitors work with the UI off too: jobs call these.
	mux.HandleFunc("GET /api/push/{token}", s.handlePush)
	mux.HandleFunc("POST /api/push/{token}", s.handlePush)

	if opts.UI {
		s.cookieName = "pingbot_" + s.instanceID()[:8]
		s.prepareSetup()
		s.routesV1(mux)
		s.routesStatic(mux)
	}

	s.srv = &http.Server{
		Addr:              opts.Addr,
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second, // "check now" may wait for a slow target
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	return s
}

// Handler is the full handler chain (for tests).
func (s *Server) Handler() http.Handler { return s.srv.Handler }

// instanceID gives each pingbot its own cookie name, so two instances
// behind one host (different path prefixes) do not overwrite each other's
// sessions.
func (s *Server) instanceID() string {
	id, err := s.db.Setting("instance_id")
	if err == nil && len(id) >= 8 {
		return id
	}
	id = hashToken(randomToken(16))
	if err := s.db.SetSetting("instance_id", id); err != nil {
		slog.Error("store instance id", "error", err)
	}
	return id
}

// prepareSetup creates a one-time setup token while no account exists.
// It is printed to the log so only someone with access to the server can
// create the first admin.
func (s *Server) prepareSetup() {
	n, err := s.db.CountUsers()
	if err != nil {
		slog.Error("count users", "error", err)
		return
	}
	if n > 0 {
		return
	}
	s.setupToken = randomToken(18)
	slog.Warn("web UI has no account yet: open it and create the admin with this setup token",
		"setup_token", s.setupToken)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy",
			"default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; "+
				"connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		slog.Error("healthz: database unreachable", "error", err)
		http.Error(w, "database unreachable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
}

// requireToken guards /api/stats. An empty api_token leaves it open (for
// internal networks); a signed-in UI session is accepted too.
func (s *Server) requireToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.opts.APIToken == "" {
			next(w, r)
			return
		}
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if ok && subtle.ConstantTimeCompare([]byte(got), []byte(s.opts.APIToken)) == 1 {
			next(w, r)
			return
		}
		if s.opts.UI {
			if _, ok := s.currentUser(r); ok {
				next(w, r)
				return
			}
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}
}

type windowStats struct {
	Downs        int     `json:"downs"`
	Degradations int     `json:"degradations"`
	DownSeconds  int64   `json:"down_seconds"`
	UptimePct    float64 `json:"uptime_pct"`
}

type targetStats struct {
	Name    string                 `json:"name"`
	Status  string                 `json:"status"`
	Since   time.Time              `json:"since"`
	Windows map[string]windowStats `json:"windows"`
}

type statsResponse struct {
	GeneratedAt time.Time     `json:"generated_at"`
	Targets     []targetStats `json:"targets"`
}

// handleStats lists the targets pingbot checks now (not every name ever
// stored), with incident-based uptime windows.
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	maxWindow := 30 * 24 * time.Hour

	statuses, err := s.db.Statuses()
	if err != nil {
		internalError(w, "stats statuses", err)
		return
	}
	incidents, err := s.db.IncidentsSince(now.Add(-maxWindow))
	if err != nil {
		internalError(w, "stats incidents", err)
		return
	}

	rows := make(map[string]store.StatusRow, len(statuses))
	for _, st := range statuses {
		rows[st.Target] = st
	}
	byTarget := make(map[string][]store.IncidentRow)
	for _, inc := range incidents {
		byTarget[inc.Target] = append(byTarget[inc.Target], inc)
	}

	resp := statsResponse{GeneratedAt: now, Targets: []targetStats{}}
	for _, t := range s.mon.Targets() {
		st, ok := rows[t.Name]
		ts := targetStats{
			Name:    t.Name,
			Status:  "unknown",
			Windows: make(map[string]windowStats, len(report.Windows)),
		}
		if ok {
			ts.Status, ts.Since = st.Status, st.UpdatedAt
		}
		for label, d := range report.Windows {
			ws := report.Aggregate(byTarget[t.Name], now, d)
			ts.Windows[label] = windowStats{
				Downs:        ws.Downs,
				Degradations: ws.Degradations,
				DownSeconds:  ws.DownSeconds,
				UptimePct:    ws.UptimePct,
			}
		}
		resp.Targets = append(resp.Targets, ts)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// --- JSON helpers ---

const maxBody = 256 << 10

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("write json", "error", err)
	}
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func internalError(w http.ResponseWriter, what string, err error) {
	slog.Error(what+" failed", "error", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

// readJSON decodes a size-limited JSON body with unknown fields rejected.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "expected application/json")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON: trailing data")
		return false
	}
	return true
}
