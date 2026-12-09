package api

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// --- public status page ---

const publicCacheTTL = 30 * time.Second

type publicDay struct {
	T    time.Time `json:"t"`
	N    int       `json:"n"`
	Fail int       `json:"fail"`
	Slow int       `json:"slow"`
}

type publicTarget struct {
	Label     string      `json:"label"`
	Status    string      `json:"status"`
	Uptime24h *float64    `json:"uptime_24h"`
	Uptime30d *float64    `json:"uptime_30d"`
	Days      []publicDay `json:"days"`
}

type publicStatus struct {
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	UpdatedAt   time.Time      `json:"updated_at"`
	Overall     string         `json:"overall"`
	Targets     []publicTarget `json:"targets"`
}

// handlePublicStatus serves the status page data. It shows only the public
// names chosen by the admin and the up/down state: no URLs, no errors.
// The response is cached so the page cannot be used to load the database.
func (s *Server) handlePublicStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.statusPage()
	if !cfg.Enabled {
		writeError(w, http.StatusNotFound, "status page is not enabled")
		return
	}
	s.publicMu.Lock()
	defer s.publicMu.Unlock()
	if s.publicCache == nil || time.Since(s.publicAt) > publicCacheTTL {
		body, err := s.buildPublicStatus(cfg)
		if err != nil {
			internalError(w, "public status", err)
			return
		}
		s.publicCache, s.publicAt = body, time.Now()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=30")
	_, _ = w.Write(s.publicCache)
}

func (s *Server) buildPublicStatus(cfg statusPageConfig) ([]byte, error) {
	now := time.Now()
	snap := s.snapshot()
	resp := publicStatus{Title: cfg.Title, Description: cfg.Description, UpdatedAt: now.UTC(), Targets: []publicTarget{}}
	down, degraded, known := 0, 0, 0
	month := now.Add(-30 * 24 * time.Hour)
	for _, pt := range cfg.Targets {
		e, ok := s.mon.Get(pt.Name)
		if !ok {
			continue
		}
		status := displayStatus(e, snap[e.Target.Name])
		switch status {
		case "down":
			down++
			known++
		case "degraded":
			degraded++
			known++
		case "up":
			known++
		}
		daily, err := s.db.CheckBuckets(e.Target.Name, month, 24*time.Hour)
		if err != nil {
			return nil, err
		}
		dayBars := fillBars(daily, month, now, 24*time.Hour)
		dayAgo := now.Add(-24 * time.Hour)
		recent, err := s.db.CheckBuckets(e.Target.Name, dayAgo, time.Hour)
		if err != nil {
			return nil, err
		}
		pub := publicTarget{
			Label:     pt.Label,
			Status:    status,
			Uptime24h: uptimeOf(fillBars(recent, dayAgo, now, time.Hour), dayAgo),
			Uptime30d: uptimeOf(dayBars, month),
		}
		for _, b := range dayBars {
			pub.Days = append(pub.Days, publicDay{T: b.T, N: b.N, Fail: b.Fail, Slow: b.Slow})
		}
		resp.Targets = append(resp.Targets, pub)
	}
	switch {
	case known == 0:
		resp.Overall = "unknown"
	case down > 0 && down == known:
		resp.Overall = "outage"
	case down > 0:
		resp.Overall = "partial"
	case degraded > 0:
		resp.Overall = "degraded"
	default:
		resp.Overall = "operational"
	}
	return json.Marshal(resp)
}

// --- embedded web UI ---

//go:embed web
var webFS embed.FS

type asset struct {
	body  []byte
	gz    []byte
	ctype string
	etag  string
}

func loadAssets() (map[string]*asset, error) {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		return nil, err
	}
	out := map[string]*asset{}
	err = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(sub, p)
		if err != nil {
			return err
		}
		out[p] = &asset{body: body, ctype: mime.TypeByExtension(path.Ext(p))}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Cache busting: pages reference assets as "assets/x?v=__V__".
	h := sha256.New()
	for p, a := range out {
		if strings.HasPrefix(p, "assets/") {
			h.Write([]byte(p))
			h.Write(a.body)
		}
	}
	ver := hex.EncodeToString(h.Sum(nil))[:12]
	for p, a := range out {
		if strings.HasSuffix(p, ".html") {
			a.body = bytes.ReplaceAll(a.body, []byte("__V__"), []byte(ver))
		}
		sum := sha256.Sum256(a.body)
		a.etag = `"` + hex.EncodeToString(sum[:8]) + `"`
		if a.ctype == "" {
			a.ctype = "application/octet-stream"
		}
		if len(a.body) > 1024 && !strings.HasPrefix(a.ctype, "image/png") {
			var buf bytes.Buffer
			zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
			_, _ = zw.Write(a.body)
			_ = zw.Close()
			a.gz = buf.Bytes()
		}
	}
	return out, nil
}

func (s *Server) routesStatic(mux *http.ServeMux) {
	assets, err := loadAssets()
	if err != nil {
		slog.Error("load web assets", "error", err)
		return
	}
	page := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			serveAsset(w, r, assets[name], "no-cache")
		}
	}
	mux.HandleFunc("GET /{$}", page("index.html"))
	mux.HandleFunc("GET /status", page("status.html"))
	mux.HandleFunc("GET /assets/{file...}", func(w http.ResponseWriter, r *http.Request) {
		a := assets["assets/"+r.PathValue("file")]
		cache := "no-cache"
		if r.URL.Query().Get("v") != "" {
			cache = "public, max-age=31536000, immutable"
		}
		serveAsset(w, r, a, cache)
	})
}

func serveAsset(w http.ResponseWriter, r *http.Request, a *asset, cache string) {
	if a == nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", a.ctype)
	h.Set("Cache-Control", cache)
	h.Set("ETag", a.etag)
	h.Set("Vary", "Accept-Encoding")
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, a.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := a.body
	if a.gz != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		body = a.gz
	}
	_, _ = w.Write(body)
}

func internalErrorLog(what string, err error) {
	slog.Error(what+" failed", "error", err)
}
