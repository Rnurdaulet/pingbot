package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/checker"
	"github.com/Rnurdaulet/pingbot/internal/config"
	"github.com/Rnurdaulet/pingbot/internal/monitor"
	"github.com/Rnurdaulet/pingbot/internal/report"
	"github.com/Rnurdaulet/pingbot/internal/state"
	"github.com/Rnurdaulet/pingbot/internal/store"
	"github.com/Rnurdaulet/pingbot/internal/telegram"
)

const maxMute = 7 * 24 * time.Hour

func (s *Server) routesV1(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/session", s.handleSession)
	mux.HandleFunc("POST /api/v1/setup", s.handleSetup)
	mux.HandleFunc("POST /api/v1/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/logout", s.handleLogout)

	u := s.requireUser
	mux.HandleFunc("POST /api/v1/password", u(s.handlePassword))
	mux.HandleFunc("GET /api/v1/users", u(s.handleUsers))
	mux.HandleFunc("POST /api/v1/users", u(s.handleCreateUser))
	mux.HandleFunc("DELETE /api/v1/users/{id}", u(s.handleDeleteUser))

	mux.HandleFunc("GET /api/v1/info", u(s.handleInfo))
	mux.HandleFunc("GET /api/v1/overview", u(s.handleOverview))
	mux.HandleFunc("POST /api/v1/targets", u(s.handleCreateTarget))
	mux.HandleFunc("POST /api/v1/test", u(s.handleTestTarget))
	mux.HandleFunc("GET /api/v1/targets/{name}", u(s.handleTarget))
	mux.HandleFunc("PUT /api/v1/targets/{name}", u(s.handleUpdateTarget))
	mux.HandleFunc("DELETE /api/v1/targets/{name}", u(s.handleDeleteTarget))
	mux.HandleFunc("POST /api/v1/targets/{name}/pause", u(s.handlePause))
	mux.HandleFunc("POST /api/v1/targets/{name}/check", u(s.handleCheckNow))
	mux.HandleFunc("GET /api/v1/targets/{name}/history", u(s.handleHistory))
	mux.HandleFunc("GET /api/v1/incidents", u(s.handleIncidents))
	mux.HandleFunc("POST /api/v1/mute", u(s.handleMute))
	mux.HandleFunc("DELETE /api/v1/mute", u(s.handleUnmute))
	mux.HandleFunc("PUT /api/v1/targets/{name}/override", u(s.handlePutOverride))
	mux.HandleFunc("DELETE /api/v1/targets/{name}/override", u(s.handleDeleteOverride))
	mux.HandleFunc("GET /api/v1/notifications", u(s.handleGetNotifications))
	mux.HandleFunc("PUT /api/v1/notifications", u(s.handlePutNotifications))
	mux.HandleFunc("POST /api/v1/notifications/test", u(s.handleTestNotification))
	mux.HandleFunc("GET /api/v1/status-page", u(s.handleGetStatusPage))
	mux.HandleFunc("PUT /api/v1/status-page", u(s.handlePutStatusPage))

	mux.HandleFunc("GET /api/public/status", s.handlePublicStatus)
}

// --- session, setup, login ---

type userView struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
}

func viewUser(u store.User) userView {
	return userView{ID: u.ID, Username: u.Username, CreatedAt: u.CreatedAt}
}

func (s *Server) setupRequired() bool {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	return s.setupToken != ""
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	resp := map[string]any{"setup_required": s.setupRequired(), "version": s.opts.Version}
	if u, ok := s.currentUser(r); ok {
		resp["user"] = viewUser(u)
	}
	writeJSON(w, http.StatusOK, resp)
}

type credentials struct {
	Token    string `json:"token,omitempty"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if !s.csrfOK(r) {
		writeError(w, http.StatusForbidden, "missing "+csrfHeader+" header")
		return
	}
	ip := "ip:" + s.clientIP(r)
	if s.rateLimited(w, ip) {
		return
	}
	var c credentials
	if !readJSON(w, r, &c) {
		return
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.setupToken == "" {
		writeError(w, http.StatusConflict, "setup is already done")
		return
	}
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(c.Token)), []byte(s.setupToken)) != 1 {
		s.limit.fail(ip)
		writeError(w, http.StatusForbidden, "wrong setup token (see pingbot's log)")
		return
	}
	c.Username = strings.TrimSpace(c.Username)
	if err := validateUsername(c.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validatePassword(c.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := hashPassword(c.Password)
	if err != nil {
		internalError(w, "hash password", err)
		return
	}
	u, err := s.db.CreateUser(c.Username, hash)
	if err != nil {
		internalError(w, "create first user", err)
		return
	}
	s.setupToken = ""
	s.limit.reset(ip)
	if err := s.startSession(w, r, u.ID); err != nil {
		internalError(w, "start session", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": viewUser(u)})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.csrfOK(r) {
		writeError(w, http.StatusForbidden, "missing "+csrfHeader+" header")
		return
	}
	var c credentials
	if !readJSON(w, r, &c) {
		return
	}
	c.Username = strings.TrimSpace(c.Username)
	ipKey, userKey := "ip:"+s.clientIP(r), "user:"+strings.ToLower(c.Username)
	if s.rateLimited(w, ipKey, userKey) {
		return
	}
	u, err := s.db.UserByName(c.Username)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		internalError(w, "user lookup", err)
		return
	}
	hash := u.PasswordHash
	if err != nil {
		hash = dummyHash()
	}
	if len(c.Password) > maxPasswordLength || !checkPassword(hash, c.Password) || err != nil {
		s.limit.fail(ipKey)
		s.limit.fail(userKey)
		writeError(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	s.limit.reset(ipKey)
	s.limit.reset(userKey)
	if err := s.startSession(w, r, u.ID); err != nil {
		internalError(w, "start session", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": viewUser(u)})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !s.csrfOK(r) {
		writeError(w, http.StatusForbidden, "missing "+csrfHeader+" header")
		return
	}
	if tok := s.sessionToken(r); tok != "" {
		if err := s.db.DeleteSession(hashToken(tok)); err != nil {
			internalError(w, "delete session", err)
			return
		}
	}
	s.clearCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	key := "user:" + strings.ToLower(u.Username)
	if s.rateLimited(w, key) {
		return
	}
	if !checkPassword(u.PasswordHash, req.Current) {
		s.limit.fail(key)
		writeError(w, http.StatusForbidden, "current password is wrong")
		return
	}
	if err := validatePassword(req.New); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := hashPassword(req.New)
	if err != nil {
		internalError(w, "hash password", err)
		return
	}
	if err := s.db.SetPassword(u.ID, hash); err != nil {
		internalError(w, "set password", err)
		return
	}
	// Sign out every other session of this user.
	if err := s.db.DeleteUserSessions(u.ID, hashToken(s.sessionToken(r))); err != nil {
		internalError(w, "delete sessions", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request, _ store.User) {
	users, err := s.db.Users()
	if err != nil {
		internalError(w, "list users", err)
		return
	}
	out := make([]userView, 0, len(users))
	for _, u := range users {
		out = append(out, viewUser(u))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request, _ store.User) {
	var c credentials
	if !readJSON(w, r, &c) {
		return
	}
	c.Username = strings.TrimSpace(c.Username)
	if err := validateUsername(c.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validatePassword(c.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.db.UserByName(c.Username); err == nil {
		writeError(w, http.StatusConflict, "this username is taken")
		return
	}
	hash, err := hashPassword(c.Password)
	if err != nil {
		internalError(w, "hash password", err)
		return
	}
	u, err := s.db.CreateUser(c.Username, hash)
	if err != nil {
		internalError(w, "create user", err)
		return
	}
	writeJSON(w, http.StatusCreated, viewUser(u))
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request, me store.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad user id")
		return
	}
	if id == me.ID {
		writeError(w, http.StatusBadRequest, "you cannot delete your own account")
		return
	}
	if _, err := s.db.UserByID(id); err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err := s.db.DeleteUser(id); err != nil {
		internalError(w, "delete user", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- info ---

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request, _ store.User) {
	cfg := s.opts.Config
	d := cfg.Defaults
	info := map[string]any{
		"version":       s.opts.Version,
		"host":          report.Hostname(),
		"storage":       cfg.Storage.Driver,
		"retention":     cfg.Storage.Retention.Std().String(),
		"network_check": cfg.NetworkCheck.IsEnabled(),
		"heartbeat":     cfg.Heartbeat.URL != "",
		"api_token":     cfg.Server.APIToken != "",
		"trust_proxy":   cfg.Server.TrustProxy,
		"limits": map[string]any{
			"min_interval": monitor.MinInterval.String(),
			"max_timeout":  monitor.MaxTimeout.String(),
		},
		"defaults": map[string]any{
			"interval":       d.Interval.Std().String(),
			"timeout":        d.Timeout.Std().String(),
			"fail_threshold": d.FailThreshold,
			"ok_threshold":   d.OkThreshold,
			"ssl_warn_days":  d.SSLWarnDays,
			"remind_every":   d.RemindEvery,
			"flap_threshold": d.FlapThreshold,
			"flap_window":    d.FlapWindow.Std().String(),
		},
	}
	writeJSON(w, http.StatusOK, info)
}

// --- targets ---

type bar struct {
	T    time.Time `json:"t"`
	N    int       `json:"n"`
	Fail int       `json:"fail"`
	Slow int       `json:"slow"`
	Avg  int64     `json:"avg_ms"`
	Max  int64     `json:"max_ms"`
}

type targetSummary struct {
	Name       string              `json:"name"`
	URL        string              `json:"url"`
	Method     string              `json:"method"`
	Source     string              `json:"source"`
	Type       string              `json:"type"`
	Overridden bool                `json:"overridden,omitempty"` // config target changed in the UI
	Paused     bool                `json:"paused"`
	Interval   string              `json:"interval"`
	Status     string              `json:"status"`
	Since      *time.Time          `json:"since,omitempty"`
	Reason     string              `json:"reason,omitempty"`
	Cause      string              `json:"cause,omitempty"`
	Flapping   bool                `json:"flapping"`
	LastCheck  *time.Time          `json:"last_check,omitempty"`
	LatencyMS  int64               `json:"latency_ms"`
	StatusCode int                 `json:"status_code,omitempty"`
	LastError  string              `json:"last_error,omitempty"`
	MaxLatency int                 `json:"max_latency_ms,omitempty"`
	Uptime     map[string]*float64 `json:"uptime"`
	AvgLatency *int64              `json:"avg_latency_24h,omitempty"`
	Bars       []bar               `json:"bars"`
}

// fillBars returns one bar per step from since to now, oldest first.
func fillBars(buckets []store.Bucket, since, now time.Time, step time.Duration) []bar {
	stepMS := step.Milliseconds()
	start := since.UnixMilli() / stepMS * stepMS
	end := now.UnixMilli() / stepMS * stepMS
	byStart := make(map[int64]store.Bucket, len(buckets))
	for _, b := range buckets {
		byStart[b.Start.UnixMilli()] = b
	}
	out := make([]bar, 0, (end-start)/stepMS+1)
	for t := start; t <= end; t += stepMS {
		b := byStart[t]
		out = append(out, bar{T: time.UnixMilli(t).UTC(), N: b.Total, Fail: b.Failed, Slow: b.Slow, Avg: b.AvgLatency, Max: b.MaxLatency})
	}
	return out
}

func uptimeOf(bars []bar, from time.Time) *float64 {
	var n, fail int
	for _, b := range bars {
		if b.T.Before(from) {
			continue
		}
		n += b.N
		fail += b.Fail
	}
	if n == 0 {
		return nil
	}
	v := float64(n-fail) * 100 / float64(n)
	v = float64(int64(v*100)) / 100 // round down: 99.999 must not show as 100
	return &v
}

func avgLatency(bars []bar) *int64 {
	var sum, n int64
	for _, b := range bars {
		ok := int64(b.N - b.Fail)
		sum += b.Avg * ok
		n += ok
	}
	if n == 0 {
		return nil
	}
	v := sum / n
	return &v
}

func displayStatus(e monitor.Entry, st *state.TargetState) string {
	switch {
	case e.Paused:
		return "paused"
	case st == nil || st.Status == state.Unknown || st.Status == "":
		return "pending"
	default:
		return string(st.Status)
	}
}

func (s *Server) snapshot() map[string]*state.TargetState {
	snap := s.mgr.Snapshot()
	out := make(map[string]*state.TargetState, len(snap))
	for i := range snap {
		out[snap[i].Name] = &snap[i]
	}
	return out
}

func (s *Server) summarize(e monitor.Entry, st *state.TargetState, now time.Time) (targetSummary, error) {
	t := e.Target
	sum := targetSummary{
		Name:       t.Name,
		URL:        displayURL(t),
		Method:     t.Method,
		Source:     e.Source,
		Type:       e.Target.Type,
		Overridden: e.Override != nil,
		Paused:     e.Paused,
		Interval:   t.Interval.Std().String(),
		Status:     displayStatus(e, st),
		MaxLatency: t.MaxLatencyMS,
	}
	if st != nil && st.Status != state.Unknown {
		since := st.Since
		sum.Since = &since
		sum.Reason, sum.Cause, sum.Flapping = st.Reason, st.Cause, st.Flapping
	}
	if st != nil && !st.LastCheck.IsZero() {
		lc := st.LastCheck
		sum.LastCheck = &lc
		sum.LatencyMS, sum.StatusCode, sum.LastError = st.LatencyMS, st.StatusCode, st.LastError
	}

	day := now.Add(-24 * time.Hour)
	recent, err := s.db.CheckBuckets(t.Name, day, 30*time.Minute)
	if err != nil {
		return sum, err
	}
	sum.Bars = fillBars(recent, day, now, 30*time.Minute)
	month := now.Add(-30 * 24 * time.Hour)
	daily, err := s.db.CheckBuckets(t.Name, month, 24*time.Hour)
	if err != nil {
		return sum, err
	}
	dailyBars := fillBars(daily, month, now, 24*time.Hour)
	sum.Uptime = map[string]*float64{
		"24h": uptimeOf(sum.Bars, day),
		"7d":  uptimeOf(dailyBars, now.Add(-7*24*time.Hour)),
		"30d": uptimeOf(dailyBars, month),
	}
	sum.AvgLatency = avgLatency(sum.Bars)
	return sum, nil
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request, _ store.User) {
	now := time.Now()
	snap := s.snapshot()
	entries := s.mon.List()
	targets := make([]targetSummary, 0, len(entries))
	for _, e := range entries {
		sum, err := s.summarize(e, snap[e.Target.Name], now)
		if err != nil {
			internalError(w, "overview", err)
			return
		}
		targets = append(targets, sum)
	}
	resp := map[string]any{
		"generated_at": now.UTC(),
		"host":         report.Hostname(),
		"targets":      targets,
	}
	if until, ok := s.mgr.MuteInfo(); ok {
		resp["muted_until"] = until.UTC()
	}
	if s.opts.Telegram != nil {
		resp["telegram"] = s.opts.Telegram.Health()
	} else {
		resp["telegram"] = telegram.Health{Status: "unknown"}
	}
	writeJSON(w, http.StatusOK, resp)
}

type incidentView struct {
	Target    string     `json:"target"`
	Kind      string     `json:"kind"`
	Reason    string     `json:"reason,omitempty"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	Seconds   int64      `json:"seconds"`
}

func viewIncidents(rows []store.IncidentRow, now time.Time, only string) []incidentView {
	out := []incidentView{}
	for i := len(rows) - 1; i >= 0; i-- { // newest first
		inc := rows[i]
		if only != "" && inc.Target != only {
			continue
		}
		end := now
		if inc.EndedAt != nil {
			end = *inc.EndedAt
		}
		out = append(out, incidentView{
			Target: inc.Target, Kind: inc.Kind, Reason: inc.Reason,
			StartedAt: inc.StartedAt.UTC(), EndedAt: inc.EndedAt,
			Seconds: int64(end.Sub(inc.StartedAt).Seconds()),
		})
	}
	return out
}

// editableSpec is the target as the edit form sees it. Config targets are
// read-only and their secrets are hidden.
func editableSpec(e monitor.Entry) config.Target {
	t := e.Target
	if e.Source == monitor.SourceConfig {
		t.URL = displayURL(t)
		t.Headers = report.RedactHeaders(t.Headers)
		if t.Body != "" {
			t.Body = "(hidden)"
		}
		if t.PushToken != "" {
			t.PushToken = "" // the secret stays in config.yaml
		}
	}
	return t
}

func (s *Server) entry(w http.ResponseWriter, r *http.Request) (monitor.Entry, bool) {
	e, ok := s.mon.Get(r.PathValue("name"))
	if !ok {
		writeError(w, http.StatusNotFound, "target not found")
	}
	return e, ok
}

func (s *Server) handleTarget(w http.ResponseWriter, r *http.Request, _ store.User) {
	e, ok := s.entry(w, r)
	if !ok {
		return
	}
	now := time.Now()
	sum, err := s.summarize(e, s.snapshot()[e.Target.Name], now)
	if err != nil {
		internalError(w, "target summary", err)
		return
	}
	checks, err := s.db.RecentChecks(e.Target.Name, 50)
	if err != nil {
		internalError(w, "recent checks", err)
		return
	}
	if checks == nil {
		checks = []store.CheckRow{}
	}
	incidents, err := s.db.IncidentsSince(now.Add(-30 * 24 * time.Hour))
	if err != nil {
		internalError(w, "target incidents", err)
		return
	}
	resp := map[string]any{
		"summary":   sum,
		"spec":      editableSpec(e),
		"checks":    checks,
		"incidents": viewIncidents(incidents, now, e.Target.Name),
	}
	if base, ok := s.mon.Base(e.Target.Name); ok {
		resp["base"] = baseSettings(base)
		resp["override"] = e.Override
	}
	writeJSON(w, http.StatusOK, resp)
}

var historyRanges = map[string]struct{ span, step time.Duration }{
	"1h":  {time.Hour, time.Minute},
	"6h":  {6 * time.Hour, 5 * time.Minute},
	"24h": {24 * time.Hour, 15 * time.Minute},
	"7d":  {7 * 24 * time.Hour, 2 * time.Hour},
	"30d": {30 * 24 * time.Hour, 6 * time.Hour},
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request, _ store.User) {
	e, ok := s.entry(w, r)
	if !ok {
		return
	}
	rangeName := r.URL.Query().Get("range")
	if rangeName == "" {
		rangeName = "24h"
	}
	hr, ok := historyRanges[rangeName]
	if !ok {
		writeError(w, http.StatusBadRequest, "range must be one of 1h, 6h, 24h, 7d, 30d")
		return
	}
	now := time.Now()
	since := now.Add(-hr.span)
	buckets, err := s.db.CheckBuckets(e.Target.Name, since, hr.step)
	if err != nil {
		internalError(w, "history", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"range":   rangeName,
		"step_s":  int(hr.step.Seconds()),
		"buckets": fillBars(buckets, since, now, hr.step),
	})
}

func (s *Server) targetError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, monitor.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, monitor.ErrReadOnly):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, monitor.ErrExists):
		writeError(w, http.StatusConflict, err.Error())
	case strings.HasPrefix(err.Error(), "save target") || strings.HasPrefix(err.Error(), "delete target"):
		internalError(w, "target change", err)
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

func (s *Server) respondEntry(w http.ResponseWriter, code int, e monitor.Entry) {
	sum, err := s.summarize(e, s.snapshot()[e.Target.Name], time.Now())
	if err != nil {
		internalError(w, "target summary", err)
		return
	}
	writeJSON(w, code, sum)
}

func (s *Server) handleCreateTarget(w http.ResponseWriter, r *http.Request, _ store.User) {
	var t config.Target
	if !readJSON(w, r, &t) {
		return
	}
	e, err := s.mon.Add(t)
	if err != nil {
		s.targetError(w, err)
		return
	}
	s.respondEntry(w, http.StatusCreated, e)
}

func (s *Server) handleUpdateTarget(w http.ResponseWriter, r *http.Request, _ store.User) {
	var t config.Target
	if !readJSON(w, r, &t) {
		return
	}
	old, ok := s.entry(w, r)
	if !ok {
		return
	}
	e, err := s.mon.Update(old.Target.Name, t)
	if err != nil {
		s.targetError(w, err)
		return
	}
	if e.Target.Name != old.Target.Name {
		s.renameOnStatusPage(old.Target.Name, e.Target.Name)
	}
	s.respondEntry(w, http.StatusOK, e)
}

func (s *Server) handleDeleteTarget(w http.ResponseWriter, r *http.Request, _ store.User) {
	e, ok := s.entry(w, r)
	if !ok {
		return
	}
	if err := s.mon.Delete(e.Target.Name); err != nil {
		s.targetError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePause(w http.ResponseWriter, r *http.Request, _ store.User) {
	var req struct {
		Paused bool `json:"paused"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	e, err := s.mon.SetPaused(r.PathValue("name"), req.Paused)
	if err != nil {
		s.targetError(w, err)
		return
	}
	s.respondEntry(w, http.StatusOK, e)
}

type checkView struct {
	Result     string `json:"result"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMS  int64  `json:"latency_ms"`
	Error      string `json:"error,omitempty"`
	Cause      string `json:"cause,omitempty"`
}

func viewCheck(r checker.Result) checkView {
	v := checkView{StatusCode: r.StatusCode, LatencyMS: r.Latency.Milliseconds(), Error: r.Err, Cause: r.Cause}
	switch r.Status {
	case checker.OK:
		v.Result = "ok"
	case checker.Slow:
		v.Result = "slow"
	default:
		v.Result = "fail"
	}
	return v
}

func (s *Server) handleCheckNow(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), monitor.MaxTimeout+5*time.Second)
	defer cancel()
	_, res, err := s.mon.CheckNow(ctx, r.PathValue("name"))
	if err != nil {
		s.targetError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, viewCheck(res))
}

func (s *Server) handleTestTarget(w http.ResponseWriter, r *http.Request, _ store.User) {
	var t config.Target
	if !readJSON(w, r, &t) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), monitor.MaxTimeout+5*time.Second)
	defer cancel()
	res, err := s.mon.TestTarget(ctx, t)
	if err != nil {
		s.targetError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, viewCheck(res))
}

func (s *Server) handleIncidents(w http.ResponseWriter, r *http.Request, _ store.User) {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 365 {
			writeError(w, http.StatusBadRequest, "days must be 1-365")
			return
		}
		days = n
	}
	now := time.Now()
	rows, err := s.db.IncidentsSince(now.Add(-time.Duration(days) * 24 * time.Hour))
	if err != nil {
		internalError(w, "incidents", err)
		return
	}
	writeJSON(w, http.StatusOK, viewIncidents(rows, now, r.URL.Query().Get("target")))
}

func (s *Server) handleMute(w http.ResponseWriter, r *http.Request, _ store.User) {
	var req struct {
		Duration string `json:"duration"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	d, err := time.ParseDuration(req.Duration)
	if err != nil || d <= 0 {
		writeError(w, http.StatusBadRequest, "duration like 30m, 1h, 2h30m")
		return
	}
	if d > maxMute {
		writeError(w, http.StatusBadRequest, "mute is limited to 7 days")
		return
	}
	until := s.mgr.Mute(d)
	writeJSON(w, http.StatusOK, map[string]any{"muted_until": until.UTC()})
}

func (s *Server) handleUnmute(w http.ResponseWriter, r *http.Request, _ store.User) {
	s.mgr.Unmute()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- status page settings ---

const statusPageKey = "status_page"

type statusPageTarget struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

type statusPageConfig struct {
	Enabled     bool               `json:"enabled"`
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Targets     []statusPageTarget `json:"targets"`
}

func (s *Server) statusPage() statusPageConfig {
	cfg := statusPageConfig{Title: "Service status", Targets: []statusPageTarget{}}
	raw, err := s.db.Setting(statusPageKey)
	if err != nil || raw == "" {
		return cfg
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return statusPageConfig{Title: "Service status", Targets: []statusPageTarget{}}
	}
	if cfg.Targets == nil {
		cfg.Targets = []statusPageTarget{}
	}
	return cfg
}

func (s *Server) saveStatusPage(cfg statusPageConfig) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	s.publicMu.Lock()
	s.publicCache = nil
	s.publicMu.Unlock()
	return s.db.SetSetting(statusPageKey, string(raw))
}

func (s *Server) renameOnStatusPage(oldName, newName string) {
	cfg := s.statusPage()
	changed := false
	for i := range cfg.Targets {
		if cfg.Targets[i].Name == oldName {
			cfg.Targets[i].Name = newName
			changed = true
		}
	}
	if changed {
		if err := s.saveStatusPage(cfg); err != nil {
			internalErrorLog("rename on status page", err)
		}
	}
}

func (s *Server) handleGetStatusPage(w http.ResponseWriter, r *http.Request, _ store.User) {
	writeJSON(w, http.StatusOK, s.statusPage())
}

func (s *Server) handlePutStatusPage(w http.ResponseWriter, r *http.Request, _ store.User) {
	var cfg statusPageConfig
	if !readJSON(w, r, &cfg) {
		return
	}
	cfg.Title = strings.TrimSpace(cfg.Title)
	cfg.Description = strings.TrimSpace(cfg.Description)
	if cfg.Title == "" {
		cfg.Title = "Service status"
	}
	if len([]rune(cfg.Title)) > 100 || len([]rune(cfg.Description)) > 1000 {
		writeError(w, http.StatusBadRequest, "title is limited to 100 and description to 1000 characters")
		return
	}
	seen := map[string]bool{}
	clean := []statusPageTarget{}
	for _, t := range cfg.Targets {
		e, ok := s.mon.Get(t.Name)
		if !ok {
			writeError(w, http.StatusBadRequest, "unknown target "+strconv.Quote(t.Name))
			return
		}
		if seen[e.Target.Name] {
			continue
		}
		seen[e.Target.Name] = true
		label := strings.TrimSpace(t.Label)
		if label == "" {
			writeError(w, http.StatusBadRequest, "every shown target needs a public name")
			return
		}
		if len([]rune(label)) > 100 {
			writeError(w, http.StatusBadRequest, "public names are limited to 100 characters")
			return
		}
		clean = append(clean, statusPageTarget{Name: e.Target.Name, Label: label})
	}
	cfg.Targets = clean
	if err := s.saveStatusPage(cfg); err != nil {
		internalError(w, "save status page", err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

// handlePush is the URL a push target's job calls. The token is the only
// credential, so unknown tokens get a plain 404 and no detail.
// ?status=down&msg=... reports a failure from the job itself.
func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	down := strings.EqualFold(q.Get("status"), "down")
	if _, err := s.mon.Push(r.PathValue("token"), down, q.Get("msg")); err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// displayURL is a target's address without secrets. TCP targets are a bare
// host:port (nothing to hide); push targets have none.
func displayURL(t config.Target) string {
	switch t.Type {
	case config.TypeTCP:
		return t.URL
	case config.TypePush:
		return ""
	}
	return report.RedactURL(t.URL)
}
