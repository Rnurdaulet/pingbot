package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/checker"
	"github.com/Rnurdaulet/pingbot/internal/config"
	"github.com/Rnurdaulet/pingbot/internal/monitor"
	"github.com/Rnurdaulet/pingbot/internal/state"
	"github.com/Rnurdaulet/pingbot/internal/store"
	"github.com/Rnurdaulet/pingbot/internal/telegram"
)

func init() { pbkdf2Iterations = 1000 }

type nopNotifier struct{}

func (nopNotifier) SendMessage(state.Message) error { return nil }

type env struct {
	t      *testing.T
	srv    *Server
	h      http.Handler
	target *httptest.Server
	mon    *monitor.Monitor
	cookie *http.Cookie
}

func newEnv(t *testing.T) *env {
	t.Helper()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(target.Close)

	cfg, err := config.Parse([]byte(`
telegram: {bot_token: "1:x", chat_id: "1"}
storage: {driver: sqlite, path: "` + filepath.Join(t.TempDir(), "p.db") + `"}
targets:
  - name: from-config
    url: ` + target.URL + `/?token=secret-value
    headers: {Authorization: "Bearer hidden-token"}
`))
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(cfg.Storage)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	mgr := state.NewManager(nopNotifier{}, db)
	mon := monitor.New(ctx, cfg.Defaults, checker.New(), mgr, db, nil)
	mon.Start(cfg.Targets, nil)
	t.Cleanup(func() { cancel(); mon.Wait(); mgr.Close() })

	srv := NewServer(Options{Addr: ":0", UI: true, Version: "test", Config: cfg}, db, mon, mgr)
	return &env{t: t, srv: srv, h: srv.Handler(), target: target, mon: mon}
}

type resp struct {
	code int
	body []byte
	hdr  http.Header
}

func (r resp) json(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

func (e *env) do(method, path string, body any, opts ...func(*http.Request)) resp {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	req.RemoteAddr = "192.0.2.1:1234"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(csrfHeader, "1")
	if e.cookie != nil {
		req.AddCookie(e.cookie)
	}
	for _, o := range opts {
		o(req)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return resp{code: rec.Code, body: rec.Body.Bytes(), hdr: rec.Header()}
}

func (e *env) setup() {
	e.t.Helper()
	r := e.do("POST", "/api/v1/setup", credentials{Token: e.srv.setupToken, Username: "admin", Password: "correct horse"})
	if r.code != 200 {
		e.t.Fatalf("setup: %d %s", r.code, r.body)
	}
	e.cookie = sessionCookie(e.t, r)
}

func sessionCookie(t *testing.T, r resp) *http.Cookie {
	t.Helper()
	for _, c := range (&http.Response{Header: r.hdr}).Cookies() {
		if strings.HasPrefix(c.Name, "pingbot_") && c.Value != "" {
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				t.Fatalf("cookie flags: %+v", c)
			}
			return c
		}
	}
	t.Fatalf("no session cookie in %v", r.hdr)
	return nil
}

func TestSetupFlow(t *testing.T) {
	e := newEnv(t)
	var sess map[string]any
	e.do("GET", "/api/v1/session", nil).json(t, &sess)
	if sess["setup_required"] != true || sess["user"] != nil {
		t.Fatalf("session before setup: %v", sess)
	}
	if r := e.do("POST", "/api/v1/setup", credentials{Token: "wrong", Username: "admin", Password: "correct horse"}); r.code != 403 {
		t.Fatalf("wrong token: %d", r.code)
	}
	if r := e.do("POST", "/api/v1/setup", credentials{Token: e.srv.setupToken, Username: "admin", Password: "short"}); r.code != 400 {
		t.Fatalf("short password: %d", r.code)
	}
	tok := e.srv.setupToken
	e.setup()
	if r := e.do("POST", "/api/v1/setup", credentials{Token: tok, Username: "evil", Password: "correct horse"}); r.code != 409 {
		t.Fatalf("second setup: %d", r.code)
	}
	e.do("GET", "/api/v1/session", nil).json(t, &sess)
	if sess["setup_required"] != false || sess["user"] == nil {
		t.Fatalf("session after setup: %v", sess)
	}
}

func TestAuthRequiredAndCSRF(t *testing.T) {
	e := newEnv(t)
	if r := e.do("GET", "/api/v1/overview", nil); r.code != 401 {
		t.Fatalf("overview without session: %d", r.code)
	}
	e.setup()
	r := e.do("GET", "/api/v1/overview", nil)
	if r.code != 200 {
		t.Fatalf("overview: %d %s", r.code, r.body)
	}
	var ov struct {
		Telegram struct {
			Status string `json:"status"`
		} `json:"telegram"`
	}
	r.json(t, &ov)
	if ov.Telegram.Status != "unknown" { // no Telegram hook in tests
		t.Fatalf("overview telegram: %+v", ov.Telegram)
	}
	noCSRF := func(r *http.Request) { r.Header.Del(csrfHeader) }
	if r := e.do("POST", "/api/v1/mute", map[string]string{"duration": "1h"}, noCSRF); r.code != 403 {
		t.Fatalf("mute without csrf header: %d", r.code)
	}
	if r := e.do("POST", "/api/v1/login", credentials{Username: "admin", Password: "correct horse"}, noCSRF); r.code != 403 {
		t.Fatalf("login without csrf header: %d", r.code)
	}
	form := func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") }
	if r := e.do("POST", "/api/v1/mute", map[string]string{"duration": "1h"}, form); r.code != 415 {
		t.Fatalf("form content type: %d", r.code)
	}
	if r := e.do("POST", "/api/v1/mute", map[string]string{"duration": "1000h"}); r.code != 400 {
		t.Fatalf("mute over cap: %d", r.code)
	}
	// Logout invalidates the session server side.
	if r := e.do("POST", "/api/v1/logout", nil); r.code != 200 {
		t.Fatalf("logout: %d", r.code)
	}
	if r := e.do("GET", "/api/v1/overview", nil); r.code != 401 {
		t.Fatalf("overview after logout: %d", r.code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	e.setup()
	e.cookie = nil
	for i := range loginMaxFails {
		if r := e.do("POST", "/api/v1/login", credentials{Username: "admin", Password: "wrong password"}); r.code != 401 {
			t.Fatalf("attempt %d: %d", i, r.code)
		}
	}
	r := e.do("POST", "/api/v1/login", credentials{Username: "admin", Password: "correct horse"})
	if r.code != 429 || r.hdr.Get("Retry-After") == "" {
		t.Fatalf("after %d failures: %d %v", loginMaxFails, r.code, r.hdr)
	}
	// Another address is still limited for this username.
	other := func(r *http.Request) { r.RemoteAddr = "198.51.100.7:1" }
	if r := e.do("POST", "/api/v1/login", credentials{Username: "admin", Password: "correct horse"}, other); r.code != 429 {
		t.Fatalf("user bucket: %d", r.code)
	}
	if r := e.do("POST", "/api/v1/login", credentials{Username: "nobody", Password: "whatever12"}, other); r.code != 401 {
		t.Fatalf("other user from other ip: %d", r.code)
	}
}

func TestPasswordHash(t *testing.T) {
	h, err := hashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !checkPassword(h, "correct horse") || checkPassword(h, "correct horsE") || checkPassword("garbage", "x") {
		t.Fatal("checkPassword mismatch")
	}
	h2, _ := hashPassword("correct horse")
	if h == h2 {
		t.Fatal("hashes must be salted")
	}
}

func TestClientIP(t *testing.T) {
	s := &Server{}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.2:5555"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.9")
	if got := s.clientIP(r); got != "10.0.0.2" {
		t.Fatalf("untrusted proxy: %q", got)
	}
	s.opts.TrustProxy = true
	if got := s.clientIP(r); got != "203.0.113.9" {
		t.Fatalf("trusted proxy: %q", got)
	}
}

func TestTargetLifecycle(t *testing.T) {
	e := newEnv(t)
	e.setup()

	spec := map[string]any{"name": "web", "url": e.target.URL + "/", "interval": "10s"}
	if r := e.do("POST", "/api/v1/test", spec); r.code != 200 || !strings.Contains(string(r.body), `"ok"`) {
		t.Fatalf("test: %d %s", r.code, r.body)
	}
	if r := e.do("POST", "/api/v1/targets", map[string]any{"name": "fast", "url": e.target.URL, "interval": "1s"}); r.code != 400 {
		t.Fatalf("too short interval: %d %s", r.code, r.body)
	}
	if r := e.do("POST", "/api/v1/targets", map[string]any{"name": "x", "url": "ftp://example.com"}); r.code != 400 {
		t.Fatalf("bad scheme: %d", r.code)
	}
	if r := e.do("POST", "/api/v1/targets", map[string]any{"name": "x", "url": e.target.URL, "bogus": 1}); r.code != 400 {
		t.Fatalf("unknown field: %d", r.code)
	}
	if r := e.do("POST", "/api/v1/targets", spec); r.code != 201 {
		t.Fatalf("create: %d %s", r.code, r.body)
	}
	if r := e.do("POST", "/api/v1/targets", map[string]any{"name": "WEB", "url": e.target.URL}); r.code != 409 {
		t.Fatalf("duplicate (case-insensitive): %d", r.code)
	}
	if r := e.do("POST", "/api/v1/targets", map[string]any{"name": "from-config", "url": e.target.URL}); r.code != 409 {
		t.Fatalf("clash with config target: %d", r.code)
	}

	// Config targets are read-only and their secrets are hidden.
	if r := e.do("PUT", "/api/v1/targets/from-config", map[string]any{"name": "from-config", "url": e.target.URL}); r.code != 403 {
		t.Fatalf("edit config target: %d", r.code)
	}
	if r := e.do("DELETE", "/api/v1/targets/from-config", nil); r.code != 403 {
		t.Fatalf("delete config target: %d", r.code)
	}
	r := e.do("GET", "/api/v1/targets/from-config", nil)
	if r.code != 200 || strings.Contains(string(r.body), "secret-value") || strings.Contains(string(r.body), "hidden-token") {
		t.Fatalf("config target leaks secrets: %d %s", r.code, r.body)
	}
	ov := e.do("GET", "/api/v1/overview", nil)
	if strings.Contains(string(ov.body), "secret-value") {
		t.Fatalf("overview leaks query secret: %s", ov.body)
	}

	// Rename moves the status page entry along.
	if r := e.do("PUT", "/api/v1/status-page", map[string]any{"enabled": true, "title": "Acme", "targets": []map[string]string{{"name": "web", "label": "Website"}}}); r.code != 200 {
		t.Fatalf("status page: %d %s", r.code, r.body)
	}
	spec["name"] = "site"
	if r := e.do("PUT", "/api/v1/targets/web", spec); r.code != 200 {
		t.Fatalf("rename: %d %s", r.code, r.body)
	}
	if _, ok := e.mon.Get("web"); ok {
		t.Fatal("old name still present")
	}
	var sp statusPageConfig
	e.do("GET", "/api/v1/status-page", nil).json(t, &sp)
	if len(sp.Targets) != 1 || sp.Targets[0].Name != "site" {
		t.Fatalf("status page after rename: %+v", sp)
	}

	if r := e.do("POST", "/api/v1/targets/site/pause", map[string]bool{"paused": true}); r.code != 200 || !strings.Contains(string(r.body), `"paused"`) {
		t.Fatalf("pause: %d %s", r.code, r.body)
	}
	if r := e.do("POST", "/api/v1/targets/site/check", nil); r.code != 200 {
		t.Fatalf("check now: %d %s", r.code, r.body)
	}
	if r := e.do("GET", "/api/v1/targets/site/history?range=7d", nil); r.code != 200 {
		t.Fatalf("history: %d", r.code)
	}
	if r := e.do("GET", "/api/v1/targets/site/history?range=1y", nil); r.code != 400 {
		t.Fatalf("bad range: %d", r.code)
	}
	if r := e.do("DELETE", "/api/v1/targets/site", nil); r.code != 200 {
		t.Fatalf("delete: %d", r.code)
	}
	if r := e.do("GET", "/api/v1/targets/site", nil); r.code != 404 {
		t.Fatalf("get deleted: %d", r.code)
	}
}

func TestPublicStatus(t *testing.T) {
	e := newEnv(t)
	if r := e.do("GET", "/api/public/status", nil); r.code != 404 {
		t.Fatalf("disabled page: %d", r.code)
	}
	e.setup()
	if r := e.do("PUT", "/api/v1/status-page", map[string]any{"enabled": true, "title": "Acme", "targets": []map[string]string{{"name": "from-config", "label": "API"}}}); r.code != 200 {
		t.Fatalf("enable: %d %s", r.code, r.body)
	}
	e.cookie = nil
	r := e.do("GET", "/api/public/status", nil)
	if r.code != 200 {
		t.Fatalf("public: %d", r.code)
	}
	body := string(r.body)
	if strings.Contains(body, "from-config") || strings.Contains(body, "127.0.0.1") || strings.Contains(body, "secret") {
		t.Fatalf("public page leaks internals: %s", body)
	}
	var ps publicStatus
	r.json(t, &ps)
	if ps.Title != "Acme" || len(ps.Targets) != 1 || ps.Targets[0].Label != "API" || len(ps.Targets[0].Days) < 30 {
		t.Fatalf("public status: %+v", ps)
	}
}

func TestUsers(t *testing.T) {
	e := newEnv(t)
	e.setup()
	if r := e.do("POST", "/api/v1/users", credentials{Username: "bob", Password: "another pass"}); r.code != 201 {
		t.Fatalf("create user: %d %s", r.code, r.body)
	}
	if r := e.do("POST", "/api/v1/users", credentials{Username: "bob", Password: "another pass"}); r.code != 409 {
		t.Fatalf("duplicate user: %d", r.code)
	}
	if r := e.do("POST", "/api/v1/users", credentials{Username: "bad name", Password: "another pass"}); r.code != 400 {
		t.Fatalf("bad username: %d", r.code)
	}
	var users []userView
	e.do("GET", "/api/v1/users", nil).json(t, &users)
	if len(users) != 2 {
		t.Fatalf("users: %+v", users)
	}
	var me userView
	for _, u := range users {
		if u.Username == "admin" {
			me = u
		}
	}
	if r := e.do("DELETE", "/api/v1/users/"+itoa(me.ID), nil); r.code != 400 {
		t.Fatalf("delete self: %d", r.code)
	}
	if r := e.do("POST", "/api/v1/password", map[string]string{"current": "wrong one!", "new": "brand new pass"}); r.code != 403 {
		t.Fatalf("wrong current password: %d", r.code)
	}
	if r := e.do("POST", "/api/v1/password", map[string]string{"current": "correct horse", "new": "brand new pass"}); r.code != 200 {
		t.Fatalf("change password: %d %s", r.code, r.body)
	}
	e.cookie = nil
	if r := e.do("POST", "/api/v1/login", credentials{Username: "admin", Password: "brand new pass"}); r.code != 200 {
		t.Fatalf("login with new password: %d", r.code)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestStaticAndHeaders(t *testing.T) {
	e := newEnv(t)
	r := e.do("GET", "/", nil)
	if r.code != 200 || !strings.Contains(string(r.body), "assets/app.js?v=") || strings.Contains(string(r.body), "__V__") {
		t.Fatalf("index: %d %s", r.code, r.body)
	}
	if csp := r.hdr.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("csp: %q", csp)
	}
	if r.hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("nosniff missing")
	}
	gz := func(r *http.Request) { r.Header.Set("Accept-Encoding", "gzip") }
	a := e.do("GET", "/assets/app.js?v=1", nil, gz)
	if a.code != 200 || a.hdr.Get("Content-Encoding") != "gzip" || !strings.Contains(a.hdr.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset: %d %v", a.code, a.hdr)
	}
	etag := a.hdr.Get("ETag")
	if r := e.do("GET", "/assets/app.js", nil, func(r *http.Request) { r.Header.Set("If-None-Match", etag) }); r.code != 304 {
		t.Fatalf("etag revalidation: %d", r.code)
	}
	if r := e.do("GET", "/assets/../api.go", nil); r.code == 200 {
		t.Fatal("path traversal served a file")
	}
	if r := e.do("GET", "/status", nil); r.code != 200 {
		t.Fatalf("status page html: %d", r.code)
	}
	if r := e.do("GET", "/healthz", nil); r.code != 200 {
		t.Fatalf("healthz: %d", r.code)
	}
}

func TestStatsListsCurrentTargetsOnly(t *testing.T) {
	e := newEnv(t)
	// A status row of a target that no longer exists must not show up.
	if err := e.srv.db.SetStatus("removed-long-ago", "down", time.Now()); err != nil {
		t.Fatal(err)
	}
	r := e.do("GET", "/api/stats", nil)
	if r.code != 200 || strings.Contains(string(r.body), "removed-long-ago") || !strings.Contains(string(r.body), "from-config") {
		t.Fatalf("stats: %d %s", r.code, r.body)
	}
}

func TestUIDisabled(t *testing.T) {
	e := newEnv(t)
	srv := NewServer(Options{Addr: ":0", UI: false, Config: e.srv.opts.Config}, e.srv.db, e.mon, e.srv.mgr)
	for _, p := range []string{"/", "/api/v1/session", "/status"} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if rec.Code != 404 {
			t.Fatalf("%s with ui off: %d", p, rec.Code)
		}
	}
}

func TestLimiterExpires(t *testing.T) {
	l := newLimiter(2, time.Minute)
	var mu sync.Mutex
	now := time.Unix(0, 0)
	l.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	l.fail("k")
	l.fail("k")
	if _, b := l.blocked("k"); !b {
		t.Fatal("should be blocked")
	}
	mu.Lock()
	now = now.Add(2 * time.Minute)
	mu.Unlock()
	if _, b := l.blocked("k"); b {
		t.Fatal("should expire")
	}
}

// fakeTelegram records chat changes and test messages.
type fakeTelegram struct {
	chat string
	sent []string
}

func (f *fakeTelegram) Health() telegram.Health { return telegram.Health{Status: "ok"} }
func (f *fakeTelegram) ChatID() string          { return f.chat }
func (f *fakeTelegram) SetChatID(id string)     { f.chat = id }
func (f *fakeTelegram) Send(text string) error  { f.sent = append(f.sent, text); return nil }

func TestNotificationSettings(t *testing.T) {
	e := newEnv(t)
	tg := &fakeTelegram{chat: "1"}
	e.srv.opts.Telegram = tg
	e.setup()

	var n struct {
		ChatID       string          `json:"chat_id"`
		ConfigChatID string          `json:"config_chat_id"`
		Events       map[string]bool `json:"events"`
	}
	e.do("GET", "/api/v1/notifications", nil).json(t, &n)
	if n.ChatID != "" || n.ConfigChatID != "1" || !n.Events["down"] || !n.Events["remind"] {
		t.Fatalf("defaults: %+v", n)
	}

	if r := e.do("PUT", "/api/v1/notifications", map[string]any{"chat_id": "not a chat"}); r.code != 400 {
		t.Fatalf("bad chat_id: %d", r.code)
	}
	if r := e.do("PUT", "/api/v1/notifications", map[string]any{"events": map[string]bool{"nope": true}}); r.code != 400 {
		t.Fatalf("unknown kind: %d", r.code)
	}
	r := e.do("PUT", "/api/v1/notifications", map[string]any{"chat_id": "-1001234567890", "events": map[string]bool{"remind": false}})
	if r.code != 200 {
		t.Fatalf("save: %d %s", r.code, r.body)
	}
	if tg.chat != "-1001234567890" {
		t.Fatalf("chat not applied: %q", tg.chat)
	}
	e.do("GET", "/api/v1/notifications", nil).json(t, &n)
	if n.ChatID != "-1001234567890" || n.Events["remind"] || !n.Events["down"] {
		t.Fatalf("after save: %+v", n)
	}

	// Saving the config chat again means "follow the config".
	e.do("PUT", "/api/v1/notifications", map[string]any{"chat_id": "1"})
	e.do("GET", "/api/v1/notifications", nil).json(t, &n)
	if n.ChatID != "" || tg.chat != "1" {
		t.Fatalf("config chat: %+v, client %q", n, tg.chat)
	}

	if r := e.do("POST", "/api/v1/notifications/test", nil); r.code != 200 || len(tg.sent) != 1 {
		t.Fatalf("test message: %d, sent %v", r.code, tg.sent)
	}
}

func TestOverrideAPI(t *testing.T) {
	e := newEnv(t)
	e.setup()

	r := e.do("PUT", "/api/v1/targets/from-config/override", map[string]any{"interval": "45s", "fail_threshold": 4})
	if r.code != 200 {
		t.Fatalf("override: %d %s", r.code, r.body)
	}
	var d struct {
		Summary  struct{ Interval string } `json:"summary"`
		Override map[string]any            `json:"override"`
		Base     map[string]any            `json:"base"`
	}
	e.do("GET", "/api/v1/targets/from-config", nil).json(t, &d)
	if d.Override["fail_threshold"] != float64(4) || d.Base["fail_threshold"] != float64(3) || d.Summary.Interval != "45s" {
		t.Fatalf("detail after override: %+v", d)
	}
	if r := e.do("PUT", "/api/v1/targets/from-config/override", map[string]any{"interval": "1s"}); r.code != 400 {
		t.Fatalf("1s interval: %d", r.code)
	}
	if r := e.do("DELETE", "/api/v1/targets/from-config/override", nil); r.code != 200 {
		t.Fatalf("reset: %d", r.code)
	}
	d.Override = nil
	e.do("GET", "/api/v1/targets/from-config", nil).json(t, &d)
	if d.Override != nil || d.Summary.Interval != "30s" {
		t.Fatalf("after reset: %+v", d)
	}
}

func TestPushEndpoint(t *testing.T) {
	e := newEnv(t)
	e.setup()
	if r := e.do("POST", "/api/v1/targets", map[string]any{"name": "cron", "type": "push", "interval": "1m"}); r.code != 201 && r.code != 200 {
		t.Fatalf("create push target: %d %s", r.code, r.body)
	}
	var d struct {
		Spec struct {
			PushToken string `json:"push_token"`
		} `json:"spec"`
	}
	e.do("GET", "/api/v1/targets/cron", nil).json(t, &d)
	if d.Spec.PushToken == "" {
		t.Fatal("no push token in the spec")
	}
	noSession := func(r *http.Request) { r.Header.Del("Cookie") }
	if r := e.do("GET", "/api/push/"+d.Spec.PushToken, nil, noSession); r.code != 200 {
		t.Fatalf("push: %d %s", r.code, r.body)
	}
	if r := e.do("GET", "/api/push/"+d.Spec.PushToken+"?status=down&msg=disk+full", nil, noSession); r.code != 200 {
		t.Fatalf("push down: %d", r.code)
	}
	if r := e.do("GET", "/api/push/not-a-real-token-123456", nil, noSession); r.code != 404 {
		t.Fatalf("unknown token: %d", r.code)
	}
}
