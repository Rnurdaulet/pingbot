package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/Rnurdaulet/pingbot/internal/config"
	"github.com/Rnurdaulet/pingbot/internal/monitor"
	"github.com/Rnurdaulet/pingbot/internal/report"
	"github.com/Rnurdaulet/pingbot/internal/state"
	"github.com/Rnurdaulet/pingbot/internal/store"
	"github.com/Rnurdaulet/pingbot/internal/telegram"
)

// Telegram is what the API needs from the Telegram client.
type Telegram interface {
	Health() telegram.Health
	ChatID() string
	SetChatID(id string)
	Send(text string) error
}

// Notifications are alert settings changed in the web UI. They live in the
// database and win over config.yaml. The bot token stays in the config: it
// is a secret and should not travel with database backups.
type Notifications struct {
	ChatID string              `json:"chat_id"` // empty = telegram.chat_id from config.yaml
	Events map[state.Kind]bool `json:"events"`  // missing kinds are on
}

const notificationsKey = "notifications"

// chat_id is a numeric id (groups are negative) or a public @channel.
var chatIDRe = regexp.MustCompile(`^(-?\d{1,20}|@[A-Za-z][A-Za-z0-9_]{4,31})$`)

// LoadNotifications reads the saved settings; a missing or corrupt value
// gives the defaults (config chat, every alert on).
func LoadNotifications(db *store.Store) Notifications {
	n := Notifications{Events: map[state.Kind]bool{}}
	raw, err := db.Setting(notificationsKey)
	if err != nil || raw == "" {
		return n
	}
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		slog.Warn("notification settings are corrupt, using config.yaml", "error", err)
		return Notifications{Events: map[state.Kind]bool{}}
	}
	if n.Events == nil {
		n.Events = map[state.Kind]bool{}
	}
	return n
}

// ApplyNotifications puts the settings into effect.
func ApplyNotifications(n Notifications, configChat string, tg Telegram, mgr *state.Manager) {
	chat := configChat
	if n.ChatID != "" {
		chat = n.ChatID
	}
	if tg != nil {
		tg.SetChatID(chat)
	}
	mgr.SetAlertKinds(n.Events)
}

func (s *Server) configChatID() string {
	if s.opts.Config == nil {
		return ""
	}
	return s.opts.Config.Telegram.ChatID
}

func (s *Server) notificationsView(n Notifications) map[string]any {
	events := map[state.Kind]bool{}
	for _, k := range state.Kinds {
		on, set := n.Events[k]
		events[k] = !set || on
	}
	resp := map[string]any{
		"chat_id":        n.ChatID,
		"config_chat_id": s.configChatID(),
		"events":         events,
		"kinds":          state.Kinds,
		"telegram":       telegram.Health{Status: "unknown"},
	}
	if s.opts.Telegram != nil {
		resp["telegram"] = s.opts.Telegram.Health()
	}
	return resp
}

func (s *Server) handleGetNotifications(w http.ResponseWriter, _ *http.Request, _ store.User) {
	writeJSON(w, http.StatusOK, s.notificationsView(LoadNotifications(s.db)))
}

func (s *Server) handlePutNotifications(w http.ResponseWriter, r *http.Request, u store.User) {
	var n Notifications
	if !readJSON(w, r, &n) {
		return
	}
	n.ChatID = strings.TrimSpace(n.ChatID)
	if n.ChatID == s.configChatID() {
		n.ChatID = "" // same as the config: follow the config if it changes later
	}
	if n.ChatID != "" && !chatIDRe.MatchString(n.ChatID) {
		writeError(w, http.StatusBadRequest, "chat_id must be a number (groups start with -100) or @channelname")
		return
	}
	known := map[state.Kind]bool{}
	for _, k := range state.Kinds {
		known[k] = true
	}
	for k := range n.Events {
		if !known[k] {
			writeError(w, http.StatusBadRequest, "unknown alert type "+string(k))
			return
		}
	}
	raw, err := json.Marshal(n)
	if err != nil {
		internalError(w, "encode notifications", err)
		return
	}
	if err := s.db.SetSetting(notificationsKey, string(raw)); err != nil {
		internalError(w, "save notifications", err)
		return
	}
	ApplyNotifications(n, s.configChatID(), s.opts.Telegram, s.mgr)
	slog.Info("notification settings changed", "by", u.Username, "custom_chat", n.ChatID != "")
	writeJSON(w, http.StatusOK, s.notificationsView(n))
}

// handleTestNotification sends one message now, so a new chat_id can be
// checked before relying on it.
func (s *Server) handleTestNotification(w http.ResponseWriter, _ *http.Request, u store.User) {
	if s.opts.Telegram == nil {
		writeError(w, http.StatusServiceUnavailable, "Telegram is not configured")
		return
	}
	text := fmt.Sprintf("✅ pingbot test message from %s (sent by %s in the web UI)", report.Hostname(), u.Username)
	err := s.opts.Telegram.Send(text)
	resp := map[string]any{"ok": err == nil, "telegram": s.opts.Telegram.Health()}
	if err != nil {
		resp["error"] = err.Error() // already redacted by the client
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- overrides of config.yaml targets ---

// baseSettings are the config.yaml values a UI override can change, shown
// as placeholders next to the override fields.
func baseSettings(t config.Target) map[string]any {
	remind := config.Duration(t.Remind)
	return map[string]any{
		"interval":       t.Interval,
		"timeout":        t.Timeout,
		"max_latency_ms": t.MaxLatencyMS,
		"ssl_warn_days":  t.SSLWarnDays,
		"fail_threshold": t.FailThreshold,
		"ok_threshold":   t.OkThreshold,
		"remind_every":   remind,
	}
}

func (s *Server) handlePutOverride(w http.ResponseWriter, r *http.Request, u store.User) {
	var o monitor.Override
	if !readJSON(w, r, &o) {
		return
	}
	s.setOverride(w, r, u, &o)
}

func (s *Server) handleDeleteOverride(w http.ResponseWriter, r *http.Request, u store.User) {
	s.setOverride(w, r, u, nil)
}

func (s *Server) setOverride(w http.ResponseWriter, r *http.Request, u store.User, o *monitor.Override) {
	e, err := s.mon.SetOverride(r.PathValue("name"), o)
	switch {
	case errors.Is(err, monitor.ErrNotFound):
		writeError(w, http.StatusNotFound, "target not found")
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	slog.Info("target override changed in UI", "target", e.Target.Name, "by", u.Username, "reset", e.Override == nil)
	writeJSON(w, http.StatusOK, map[string]any{"name": e.Target.Name, "override": e.Override})
}
