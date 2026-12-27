package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/api"
	"github.com/Rnurdaulet/pingbot/internal/checker"
	"github.com/Rnurdaulet/pingbot/internal/config"
	"github.com/Rnurdaulet/pingbot/internal/heartbeat"
	"github.com/Rnurdaulet/pingbot/internal/monitor"
	"github.com/Rnurdaulet/pingbot/internal/report"
	"github.com/Rnurdaulet/pingbot/internal/state"
	"github.com/Rnurdaulet/pingbot/internal/store"
	"github.com/Rnurdaulet/pingbot/internal/telegram"
)

// version is set at release build time (-ldflags "-X main.version=...").
var version = ""

func main() {
	configPath := flag.String("config", "config.yaml", "path to config file")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	if err := run(*configPath); err != nil {
		slog.Error("pingbot exited with error", "error", err)
		os.Exit(1)
	}
}

func buildVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		if v := bi.Main.Version; v != "" && v != "(devel)" {
			return v
		}
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				return "dev-" + s.Value[:7]
			}
		}
	}
	return "dev"
}

func run(configPath string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	db, err := store.Open(cfg.Storage)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer db.Close()

	uiTargets := loadUITargets(db)

	tg := telegram.New(cfg.Telegram.BotToken, cfg.Telegram.ChatID)
	if err := tg.SetMyCommands(telegram.DefaultCommands()); err != nil {
		slog.Warn("telegram setMyCommands failed", "error", err)
	}

	manager := state.NewManager(tg, db)
	manager.RestoreMute(db.MuteUntil())
	// Chat and alert types changed in the web UI win over config.yaml.
	api.ApplyNotifications(api.LoadNotifications(db), cfg.Telegram.ChatID, tg, manager)
	restoreState(manager, append(append([]config.Target{}, cfg.Targets...), uiTargets...), db)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var guard *checker.NetGuard
	if cfg.NetworkCheck.IsEnabled() {
		guard = checker.NewNetGuard(cfg.NetworkCheck.URLs)
	}
	chk := checker.New()
	mon := monitor.New(ctx, cfg.Defaults, chk, manager, db, guard)
	mon.Start(cfg.Targets, uiTargets)

	if err := notifyStartup(tg, cfg, db, mon.Targets()); err != nil {
		stop()
		mon.Wait()
		manager.Close()
		return err
	}

	var wg sync.WaitGroup

	if cfg.Heartbeat.URL != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			heartbeat.Run(ctx, cfg.Heartbeat.URL, cfg.Heartbeat.Interval.Std())
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		runMaintenance(ctx, db, cfg.Storage.Retention.Std())
	}()

	srv := api.NewServer(api.Options{
		Addr:       cfg.Server.Addr,
		APIToken:   cfg.Server.APIToken,
		UI:         cfg.Server.UIEnabled(),
		TrustProxy: cfg.Server.TrustProxy,
		Version:    buildVersion(),
		Config:     cfg,
		Telegram:   tg,
	}, db, mon, manager)
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := srv.Run(ctx); err != nil {
			slog.Error("http server stopped", "error", err)
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		runBotCommands(ctx, tg, cfg, db, mon, manager)
	}()

	slog.Info("pingbot started",
		"version", buildVersion(),
		"targets", len(mon.Targets()),
		"addr", cfg.Server.Addr,
		"ui", cfg.Server.UIEnabled(),
		"heartbeat", cfg.Heartbeat.URL != "",
	)

	<-ctx.Done()
	slog.Info("shutting down")
	wg.Wait()
	mon.Wait()
	// Flush queued alerts before exiting.
	manager.Close()
	return nil
}

// loadUITargets reads targets created in the web UI. A read error is logged
// and pingbot starts with config targets only.
func loadUITargets(db *store.Store) []config.Target {
	stored, err := db.UITargets()
	if err != nil {
		slog.Error("load ui targets failed", "error", err)
		return nil
	}
	out := make([]config.Target, 0, len(stored))
	for _, st := range stored {
		out = append(out, st.Target)
	}
	return out
}

// runMaintenance prunes old check history and expired sessions hourly.
func runMaintenance(ctx context.Context, db *store.Store, retention time.Duration) {
	prune := func() {
		now := time.Now()
		if retention > 0 {
			if n, err := db.PruneChecks(now.Add(-retention)); err != nil {
				slog.Error("prune check history", "error", err)
			} else if n > 0 {
				slog.Info("pruned check history", "rows", n)
			}
		}
		if err := db.PruneSessions(now); err != nil {
			slog.Error("prune sessions", "error", err)
		}
	}
	prune()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			prune()
		}
	}
}

// restoreState seeds trackers from the last status and open incidents.
// since is the latest open incident of that kind, or the status row's updated_at.
// A load error is logged and startup continues.
func restoreState(manager *state.Manager, targets []config.Target, db *store.Store) {
	statuses, err := db.Statuses()
	if err != nil {
		slog.Warn("restore statuses failed", "error", err)
		return
	}
	open, err := db.OpenIncidents()
	if err != nil {
		slog.Warn("restore open incidents failed", "error", err)
		open = nil
	}

	byName := make(map[string]store.StatusRow, len(statuses))
	for _, row := range statuses {
		byName[row.Target] = row
	}

	for _, target := range targets {
		row, ok := byName[target.Name]
		if !ok {
			continue
		}
		since := row.UpdatedAt
		var latest time.Time
		reason := ""
		found := false
		for _, inc := range open {
			if inc.Target != target.Name || inc.Kind != row.Status {
				continue
			}
			if !found || inc.StartedAt.After(latest) {
				latest = inc.StartedAt
				reason = inc.Reason
				found = true
			}
		}
		if found {
			since = latest
		}
		manager.Restore(target.Name, state.Status(row.Status), since, reason)
	}
}

func notifyStartup(tg *telegram.Client, cfg *config.Config, db *store.Store, targets []config.Target) error {
	if !cfg.Telegram.StartupNotifyEnabled() {
		return nil
	}

	statuses := map[string]string{}
	if rows, err := db.Statuses(); err != nil {
		slog.Warn("startup status lookup failed", "error", err)
	} else {
		statuses = report.StatusMap(rows)
	}

	msg := report.FormatStartup(report.Hostname(), targets, statuses)
	if err := tg.Send(msg); err != nil {
		if cfg.Telegram.RequireOnStart {
			return fmt.Errorf("telegram require_on_start: %w", err)
		}
		slog.Error("telegram startup notify failed", "error", err)
	}
	return nil
}
