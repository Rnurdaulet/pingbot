// Package monitor owns the set of checked targets: those from config.yaml
// (read-only) and those created in the web UI (stored in the database). It
// runs one goroutine per active target and can add, change, pause and
// remove targets while pingbot runs.
package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/checker"
	"github.com/Rnurdaulet/pingbot/internal/config"
	"github.com/Rnurdaulet/pingbot/internal/state"
)

const (
	SourceConfig = "config"
	SourceUI     = "ui"
)

var (
	ErrNotFound = errors.New("target not found")
	ErrReadOnly = errors.New("target comes from config.yaml; change it there")
	ErrExists   = errors.New("a target with this name already exists")
)

// Store is what the monitor needs from the database.
type Store interface {
	RecordCheck(target string, at time.Time, result int, latency time.Duration, code int, errText string) error
	SaveUITarget(oldName string, t config.Target) error
	DeleteTargetData(name string) error
	Setting(key string) (string, error)
	SetSetting(key, value string) error
}

// Entry is one target with where it comes from.
type Entry struct {
	Target config.Target `json:"target"`
	Source string        `json:"source"`
	Paused bool          `json:"paused"`
	// Override is set for a config.yaml target changed in the UI; Target
	// already includes it.
	Override *Override `json:"override,omitempty"`
}

type runner struct {
	entry Entry
	base  config.Target // config.yaml version, before the override
	// push targets: when checks started and when the last push came.
	started, lastPush time.Time
	cancel            context.CancelFunc
	done              chan struct{}
}

type Monitor struct {
	ctx      context.Context
	defaults config.Defaults
	chk      *checker.Checker
	mgr      *state.Manager
	db       Store
	guard    *checker.NetGuard

	mu      sync.Mutex
	order   []string // config targets first (file order), then UI targets by name
	targets map[string]*runner
	wg      sync.WaitGroup
}

func New(ctx context.Context, defaults config.Defaults, chk *checker.Checker, mgr *state.Manager, db Store, guard *checker.NetGuard) *Monitor {
	return &Monitor{
		ctx:      ctx,
		defaults: defaults,
		chk:      chk,
		mgr:      mgr,
		db:       db,
		guard:    guard,
		targets:  make(map[string]*runner),
	}
}

// Start loads both target sets and starts checking. A UI target whose name
// clashes with a config target is skipped with a warning.
func (m *Monitor) Start(fromConfig []config.Target, fromUI []config.Target) {
	paused := m.loadPaused()
	overrides := m.loadOverrides()
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, base := range fromConfig {
		e := Entry{Target: base, Source: SourceConfig, Paused: paused[base.Name]}
		if o, ok := overrides[base.Name]; ok && !o.Empty() {
			if merged := o.apply(base); o.validate(merged) != nil {
				slog.Warn("stored override no longer valid, using config.yaml values", "target", base.Name)
			} else {
				e.Target, e.Override = merged, &o
			}
		}
		m.addLocked(e)
		m.targets[base.Name].base = base
	}
	sort.Slice(fromUI, func(i, j int) bool { return fromUI[i].Name < fromUI[j].Name })
	for _, t := range fromUI {
		if m.findLocked(t.Name) != nil {
			slog.Warn("ui target shadowed by a config target with the same name, skipping", "target", t.Name)
			continue
		}
		m.defaults.Apply(&t)
		if err := config.ValidateTarget(t); err != nil {
			slog.Warn("stored ui target is invalid, skipping", "target", t.Name, "error", err)
			continue
		}
		m.addLocked(Entry{Target: t, Source: SourceUI, Paused: paused[t.Name]})
	}
}

func (m *Monitor) addLocked(e Entry) {
	r := &runner{entry: e}
	m.targets[e.Target.Name] = r
	m.order = append(m.order, e.Target.Name)
	if !e.Paused {
		m.startLocked(r)
	}
}

func (m *Monitor) startLocked(r *runner) {
	ctx, cancel := context.WithCancel(m.ctx)
	r.cancel, r.done = cancel, make(chan struct{})
	t := r.entry.Target
	r.started = time.Now()
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer close(r.done)
		if t.Type == config.TypePush {
			m.runPush(ctx, r, t)
			return
		}
		m.run(ctx, t)
	}()
}

// stopLocked stops a runner and waits for its loop to exit, so no check of
// an old version of the target lands after the change.
func (m *Monitor) stopLocked(r *runner) {
	if r.cancel == nil {
		return
	}
	r.cancel()
	<-r.done
	r.cancel, r.done = nil, nil
}

// Wait blocks until every target loop has exited (after ctx is cancelled).
func (m *Monitor) Wait() { m.wg.Wait() }

func (m *Monitor) run(ctx context.Context, t config.Target) {
	ticker := newImmediateTicker(t.Interval.Std())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C():
			m.checkOnce(ctx, t)
		}
	}
}

func (m *Monitor) checkOnce(ctx context.Context, t config.Target) {
	r := m.chk.Check(ctx, t)
	if ctx.Err() != nil {
		// Shutdown or target change cancelled the request: not a real failure.
		return
	}
	if r.Status == checker.Fail && !m.guard.Online(ctx) {
		// Our own network is down; counting this would raise a false DOWN.
		return
	}
	m.record(t, r)
}

// record stores a check result and updates the alert state.
func (m *Monitor) record(t config.Target, r checker.Result) {
	if err := m.db.RecordCheck(t.Name, time.Now(), int(r.Status), r.Latency, r.StatusCode, r.Err); err != nil {
		slog.Error("store record check", "target", t.Name, "error", err)
	}
	m.mgr.Apply(t, r)
}

// List returns all targets in display order.
func (m *Monitor) List() []Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Entry, 0, len(m.order))
	for _, name := range m.order {
		out = append(out, m.targets[name].entry)
	}
	return out
}

// Targets returns the target definitions in display order.
func (m *Monitor) Targets() []config.Target {
	entries := m.List()
	out := make([]config.Target, len(entries))
	for i, e := range entries {
		out[i] = e.Target
	}
	return out
}

// Get finds a target by name, case-insensitively.
func (m *Monitor) Get(name string) (Entry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.findLocked(name); r != nil {
		return r.entry, true
	}
	return Entry{}, false
}

func (m *Monitor) findLocked(name string) *runner {
	if r, ok := m.targets[name]; ok {
		return r
	}
	for n, r := range m.targets {
		if strings.EqualFold(n, name) {
			return r
		}
	}
	return nil
}

// Limits for targets created in the UI (config.yaml targets are trusted).
const (
	MinInterval = 5 * time.Second
	MaxTimeout  = 60 * time.Second
	MaxHeaders  = 30
)

// Prepare applies defaults and validates a target from the UI.
func (m *Monitor) Prepare(t config.Target) (config.Target, error) {
	t.Name = strings.TrimSpace(t.Name)
	t.URL = strings.TrimSpace(t.URL)
	if strings.ContainsFunc(t.Name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return t, fmt.Errorf("target name must not contain control characters")
	}
	if len(t.Headers) > MaxHeaders {
		return t, fmt.Errorf("at most %d headers", MaxHeaders)
	}
	for k := range t.Headers {
		if strings.TrimSpace(k) == "" || strings.ContainsAny(k, " \t\r\n:") {
			return t, fmt.Errorf("invalid header name %q", k)
		}
	}
	m.defaults.Apply(&t)
	switch {
	case t.Type != config.TypePush:
		t.PushToken = "" // left over after switching the type
	case t.PushToken == "":
		t.PushToken = newPushToken()
	}
	if err := config.ValidateTarget(t); err != nil {
		return t, err
	}
	if t.Interval.Std() < MinInterval {
		return t, fmt.Errorf("interval must be at least %s", MinInterval)
	}
	if t.Timeout.Std() > MaxTimeout {
		return t, fmt.Errorf("timeout must be at most %s", MaxTimeout)
	}
	return t, nil
}

// Add creates a UI target and starts checking it.
func (m *Monitor) Add(t config.Target) (Entry, error) {
	t, err := m.Prepare(t)
	if err != nil {
		return Entry{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.findLocked(t.Name) != nil {
		return Entry{}, ErrExists
	}
	if t.PushToken != "" && m.pushTokenTakenLocked(t.PushToken, nil) {
		return Entry{}, fmt.Errorf("push token is used by another target")
	}
	if err := m.db.SaveUITarget("", stripResolved(t)); err != nil {
		return Entry{}, fmt.Errorf("save target: %w", err)
	}
	e := Entry{Target: t, Source: SourceUI}
	m.addLocked(e)
	m.resortLocked()
	slog.Info("target added", "target", t.Name)
	return e, nil
}

// Update replaces a UI target (possibly renaming it) and restarts its loop.
func (m *Monitor) Update(name string, t config.Target) (Entry, error) {
	t, err := m.Prepare(t)
	if err != nil {
		return Entry{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.findLocked(name)
	if r == nil {
		return Entry{}, ErrNotFound
	}
	if r.entry.Source != SourceUI {
		return Entry{}, ErrReadOnly
	}
	oldName := r.entry.Target.Name
	if other := m.findLocked(t.Name); other != nil && other != r {
		return Entry{}, ErrExists
	}
	if t.PushToken != "" && m.pushTokenTakenLocked(t.PushToken, r) {
		return Entry{}, fmt.Errorf("push token is used by another target")
	}
	m.stopLocked(r)
	if err := m.db.SaveUITarget(oldName, stripResolved(t)); err != nil {
		if !r.entry.Paused {
			m.startLocked(r)
		}
		return Entry{}, fmt.Errorf("save target: %w", err)
	}
	if oldName != t.Name {
		m.mgr.Forget(oldName)
		delete(m.targets, oldName)
		m.targets[t.Name] = r
		for i, n := range m.order {
			if n == oldName {
				m.order[i] = t.Name
			}
		}
		m.resortLocked()
		m.renamePausedLocked(oldName, t.Name)
	}
	r.entry.Target = t
	if !r.entry.Paused {
		m.startLocked(r)
	}
	slog.Info("target updated", "target", t.Name)
	return r.entry, nil
}

// Delete stops a UI target and removes it with its history.
func (m *Monitor) Delete(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.findLocked(name)
	if r == nil {
		return ErrNotFound
	}
	if r.entry.Source != SourceUI {
		return ErrReadOnly
	}
	m.stopLocked(r)
	name = r.entry.Target.Name
	if err := m.db.DeleteTargetData(name); err != nil {
		if !r.entry.Paused {
			m.startLocked(r)
		}
		return fmt.Errorf("delete target: %w", err)
	}
	m.mgr.Forget(name)
	delete(m.targets, name)
	for i, n := range m.order {
		if n == name {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.setPausedLocked(name, false)
	slog.Info("target deleted", "target", name)
	return nil
}

// SetPaused stops or resumes checks of any target (config targets too).
func (m *Monitor) SetPaused(name string, paused bool) (Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.findLocked(name)
	if r == nil {
		return Entry{}, ErrNotFound
	}
	if r.entry.Paused == paused {
		return r.entry, nil
	}
	r.entry.Paused = paused
	if paused {
		m.stopLocked(r)
	} else {
		m.startLocked(r)
	}
	m.setPausedLocked(r.entry.Target.Name, paused)
	slog.Info("target pause changed", "target", r.entry.Target.Name, "paused", paused)
	return r.entry, nil
}

// CheckNow runs a one-off check without changing alert state.
func (m *Monitor) CheckNow(ctx context.Context, name string) (config.Target, checker.Result, error) {
	e, ok := m.Get(name)
	if !ok {
		return config.Target{}, checker.Result{}, ErrNotFound
	}
	if e.Target.Type == config.TypePush {
		return e.Target, m.pushResult(e.Target.Name), nil
	}
	return e.Target, m.chk.Check(ctx, e.Target), nil
}

// TestTarget runs a check of an unsaved target definition (form "Test" button).
func (m *Monitor) TestTarget(ctx context.Context, t config.Target) (checker.Result, error) {
	t, err := m.Prepare(t)
	if err != nil {
		return checker.Result{}, err
	}
	if t.Type == config.TypePush {
		return checker.Result{}, fmt.Errorf("a push monitor cannot be tested: save it and call its push URL")
	}
	return m.chk.Check(ctx, t), nil
}

func (m *Monitor) resortLocked() {
	var cfg, ui []string
	for _, n := range m.order {
		if m.targets[n].entry.Source == SourceConfig {
			cfg = append(cfg, n)
		} else {
			ui = append(ui, n)
		}
	}
	sort.Strings(ui)
	m.order = append(cfg, ui...)
}

// --- paused set, persisted as a JSON list in settings ---

const pausedKey = "paused_targets"

func (m *Monitor) loadPaused() map[string]bool {
	out := map[string]bool{}
	raw, err := m.db.Setting(pausedKey)
	if err != nil || raw == "" {
		return out
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		slog.Warn("paused targets setting is corrupt, ignoring", "error", err)
		return out
	}
	for _, n := range names {
		out[n] = true
	}
	return out
}

func (m *Monitor) setPausedLocked(name string, paused bool) {
	set := m.loadPaused()
	if paused {
		set[name] = true
	} else {
		delete(set, name)
	}
	m.savePaused(set)
}

func (m *Monitor) renamePausedLocked(oldName, newName string) {
	set := m.loadPaused()
	if set[oldName] {
		delete(set, oldName)
		set[newName] = true
		m.savePaused(set)
	}
}

func (m *Monitor) savePaused(set map[string]bool) {
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	raw, _ := json.Marshal(names)
	if err := m.db.SetSetting(pausedKey, string(raw)); err != nil {
		slog.Error("store paused targets", "error", err)
	}
}

// stripResolved stores only what the user set; defaults are applied on load,
// so changing defaults in config.yaml also affects UI targets.
func stripResolved(t config.Target) config.Target {
	t.SSLWarnDays, t.Remind, t.FlapLimit, t.FlapWindow = 0, 0, 0, 0
	return t
}
