package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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

const defaultIncidentLimit = 10

type statusStore interface {
	Statuses() ([]store.StatusRow, error)
	IncidentsSince(since time.Time) ([]store.IncidentRow, error)
	RecentDowns(limit int) ([]store.IncidentRow, error)
}

// maxMute caps /mute so a typo like /mute 1000h cannot silence alerts for weeks.
const maxMute = 7 * 24 * time.Hour

// targetSource is what the bot needs from the monitor.
type targetSource interface {
	Targets() []config.Target
	Get(name string) (monitor.Entry, bool)
	CheckNow(ctx context.Context, name string) (config.Target, checker.Result, error)
}

// runBotCommands long-polls Telegram for chat commands and inline callbacks.
func runBotCommands(ctx context.Context, tg *telegram.Client, cfg *config.Config, db statusStore, mon targetSource, manager *state.Manager) {
	offset := 0
	var retry time.Duration
	defer func() {
		// Confirm handled updates so a restart does not replay them.
		if offset == 0 {
			return
		}
		cctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := tg.GetUpdates(cctx, offset, 0); err != nil {
			slog.Warn("telegram confirm updates on shutdown failed", "error", err)
		}
	}()
	for {
		if ctx.Err() != nil {
			return
		}

		updates, err := tg.GetUpdates(ctx, offset, 30)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return
			}
			// Back off on repeated failures (bad token, 409 from a second
			// poller, network down) instead of retrying every few seconds.
			retry = min(max(retry*2, 3*time.Second), time.Minute)
			slog.Warn("telegram getUpdates failed", "error", err, "retry_in", retry)
			select {
			case <-ctx.Done():
				return
			case <-time.After(retry):
			}
			continue
		}
		retry = 0

		for _, u := range updates {
			offset = u.UpdateID + 1

			if u.CallbackQuery != nil {
				handleCallback(ctx, tg, mon, manager, u.CallbackQuery)
				continue
			}

			if u.Message == nil || u.Message.Text == "" {
				continue
			}
			if !tg.AllowedChat(u.Message.Chat.ID) {
				continue
			}

			text := u.Message.Text
			cmd := telegram.Command(text)
			args := telegram.Args(text)

			var reply string
			switch cmd {
			case "status", "start":
				reply = buildStatusReply(mon.Targets(), db)
			case "stats", "history":
				reply = buildStatsReply(mon.Targets(), db)
			case "incidents":
				reply = buildIncidentsReply(db, args)
			case "check":
				reply = buildCheckReply(ctx, mon, strings.Join(args, " "))
			case "mute":
				reply = buildMuteReply(manager, args)
			case "unmute":
				manager.Unmute()
				reply = "alerts unmuted"
			case "info":
				reply = report.FormatInfo(cfg)
			case "help":
				reply = helpText()
			default:
				continue
			}

			if err := tg.Send(reply); err != nil {
				slog.Error("telegram command reply failed", "cmd", cmd, "error", err)
			}
		}
	}
}

func handleCallback(ctx context.Context, tg *telegram.Client, mon targetSource, manager *state.Manager, cb *telegram.CallbackQuery) {
	chatID := int64(0)
	if cb.Message != nil {
		chatID = cb.Message.Chat.ID
	}
	if chatID == 0 || !tg.AllowedChat(chatID) {
		_ = tg.AnswerCallback(cb.ID, "unauthorized")
		return
	}

	switch cb.Data {
	case telegram.CallbackMute1h:
		until := manager.Mute(time.Hour)
		_ = tg.AnswerCallback(cb.ID, "muted 1h")
		msg := fmt.Sprintf("alerts muted for 1h (until %s UTC)", until.UTC().Format("15:04"))
		if err := tg.Send(msg); err != nil {
			slog.Error("telegram mute callback reply failed", "error", err)
		}

	default:
		if target, ok := telegram.ParseCheckCallback(cb.Data); ok {
			_ = tg.AnswerCallback(cb.ID, "checking…")
			reply := buildCheckReply(ctx, mon, target)
			if err := tg.Send(reply); err != nil {
				slog.Error("telegram check callback reply failed", "error", err)
			}
			return
		}
		_ = tg.AnswerCallback(cb.ID, "unknown action")
	}
}

func helpText() string {
	return strings.TrimSpace(`
commands:
/status — current status
/stats — uptime 24h / 7d / 30d
/incidents [N] — last N downs (default 10)
/check <target> — live HTTP check
/info — config summary (secrets redacted)
/mute <duration> — silence alerts (e.g. 1h, 30m)
/unmute — resume alerts
/help — this list

DOWN alerts include Check and Mute 1h buttons.
`)
}

func buildStatusReply(targets []config.Target, db statusStore) string {
	rows, err := db.Statuses()
	if err != nil {
		slog.Error("status lookup failed", "error", err)
		return "pingbot status: failed to read store"
	}
	statuses := report.StatusMap(rows)
	return report.FormatStatus(report.Hostname(), targets, statuses)
}

func buildStatsReply(targets []config.Target, db statusStore) string {
	now := time.Now().UTC()
	rows, err := db.Statuses()
	if err != nil {
		slog.Error("stats status lookup failed", "error", err)
		return "pingbot stats: failed to read store"
	}
	statuses := report.StatusMap(rows)

	incidents, err := db.IncidentsSince(now.Add(-30 * 24 * time.Hour))
	if err != nil {
		slog.Error("stats incidents lookup failed", "error", err)
		return "pingbot stats: failed to read incidents"
	}
	return report.FormatStats(report.Hostname(), targets, statuses, incidents, now)
}

func buildIncidentsReply(db statusStore, args []string) string {
	limit := defaultIncidentLimit
	if len(args) >= 1 {
		n, err := strconv.Atoi(args[0])
		if err != nil || n <= 0 {
			return "usage: /incidents [N]  (N = positive number)"
		}
		if n > 50 {
			n = 50
		}
		limit = n
	}
	rows, err := db.RecentDowns(limit)
	if err != nil {
		slog.Error("incidents lookup failed", "error", err)
		return "pingbot incidents: failed to read store"
	}
	return report.FormatIncidents(rows, limit)
}

func buildCheckReply(ctx context.Context, mon targetSource, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "usage: /check <target>"
	}
	t, r, err := mon.CheckNow(ctx, name)
	if err != nil {
		return fmt.Sprintf("unknown target %q\nuse /status to list names", name)
	}
	switch r.Status {
	case checker.OK:
		return report.FormatCheck(t.Name, "ok", r.StatusCode, r.Latency, "", t.MaxLatencyMS)
	case checker.Slow:
		return report.FormatCheck(t.Name, "slow", r.StatusCode, r.Latency, "", t.MaxLatencyMS)
	default:
		return report.FormatCheck(t.Name, "fail", r.StatusCode, r.Latency, r.Err, t.MaxLatencyMS)
	}
}

func buildMuteReply(manager *state.Manager, args []string) string {
	if len(args) < 1 {
		if until, ok := manager.MuteInfo(); ok {
			left := time.Until(until).Round(time.Second)
			return fmt.Sprintf("alerts muted until %s UTC (%s left)\nusage: /mute <duration>  e.g. /mute 1h",
				until.UTC().Format("2006-01-02 15:04"), report.FormatDuration(left))
		}
		return "alerts are not muted\nusage: /mute <duration>  e.g. /mute 1h"
	}

	d, err := time.ParseDuration(args[0])
	if err != nil || d <= 0 {
		return "usage: /mute <duration>  e.g. 30m, 1h, 2h30m"
	}
	if d > maxMute {
		return "mute is limited to 7 days (168h)"
	}
	until := manager.Mute(d)
	return fmt.Sprintf("alerts muted for %s (until %s UTC)",
		report.FormatDuration(d), until.UTC().Format("2006-01-02 15:04"))
}
