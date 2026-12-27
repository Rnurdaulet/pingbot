package monitor

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/Rnurdaulet/pingbot/internal/config"
)

// Override changes check and alert settings of a config.yaml target from the
// web UI. Name, URL, method, headers and body stay in the file. Nil fields
// keep the config value. Overrides live in the database, not in the file.
type Override struct {
	Interval      *config.Duration `json:"interval,omitempty"`
	Timeout       *config.Duration `json:"timeout,omitempty"`
	MaxLatencyMS  *int             `json:"max_latency_ms,omitempty"`
	SSLWarnDays   *int             `json:"ssl_warn_days,omitempty"`
	FailThreshold *int             `json:"fail_threshold,omitempty"`
	OkThreshold   *int             `json:"ok_threshold,omitempty"`
	RemindEvery   *config.Duration `json:"remind_every,omitempty"`
}

// Empty reports whether the override changes nothing.
func (o Override) Empty() bool {
	return o.Interval == nil && o.Timeout == nil && o.MaxLatencyMS == nil && o.SSLWarnDays == nil &&
		o.FailThreshold == nil && o.OkThreshold == nil && o.RemindEvery == nil
}

// apply returns base (a resolved config target) with the override on top.
func (o Override) apply(base config.Target) config.Target {
	t := base
	if o.Interval != nil {
		t.Interval = *o.Interval
	}
	if o.Timeout != nil {
		t.Timeout = *o.Timeout
	}
	if o.MaxLatencyMS != nil {
		t.MaxLatencyMS = *o.MaxLatencyMS
	}
	if o.SSLWarnDays != nil {
		v := *o.SSLWarnDays
		t.SSLWarn, t.SSLWarnDays = &v, v
	}
	if o.FailThreshold != nil {
		t.FailThreshold = *o.FailThreshold
	}
	if o.OkThreshold != nil {
		t.OkThreshold = *o.OkThreshold
	}
	if o.RemindEvery != nil {
		v := *o.RemindEvery
		t.RemindEvery, t.Remind = &v, v.Std()
	}
	return t
}

// validate checks the merged target. The UI limits apply only to the
// fields the override sets: config.yaml itself is trusted.
func (o Override) validate(t config.Target) error {
	if err := config.ValidateTarget(t); err != nil {
		return err
	}
	if o.Interval != nil && t.Interval.Std() < MinInterval {
		return fmt.Errorf("interval must be at least %s", MinInterval)
	}
	if o.Timeout != nil && t.Timeout.Std() > MaxTimeout {
		return fmt.Errorf("timeout must be at most %s", MaxTimeout)
	}
	if t.MaxLatencyMS < 0 || t.SSLWarnDays < 0 || t.Remind < 0 {
		return fmt.Errorf("values must not be negative")
	}
	return nil
}

// --- persisted as one JSON object in settings: {"target name": {...}} ---

const overridesKey = "target_overrides"

func (m *Monitor) loadOverrides() map[string]Override {
	out := map[string]Override{}
	raw, err := m.db.Setting(overridesKey)
	if err != nil || raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		slog.Warn("target overrides setting is corrupt, ignoring", "error", err)
		return map[string]Override{}
	}
	return out
}

func (m *Monitor) saveOverrides(set map[string]Override) error {
	raw, err := json.Marshal(set)
	if err != nil {
		return err
	}
	return m.db.SetSetting(overridesKey, string(raw))
}

// SetOverride changes (or with nil, resets) the UI override of a config.yaml
// target and restarts its checks with the new settings.
func (m *Monitor) SetOverride(name string, o *Override) (Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.findLocked(name)
	if r == nil {
		return Entry{}, ErrNotFound
	}
	if r.entry.Source != SourceConfig {
		return Entry{}, fmt.Errorf("only targets from config.yaml have overrides; edit this one directly")
	}
	if o != nil && o.Empty() {
		o = nil
	}
	merged := r.base
	if o != nil {
		merged = o.apply(r.base)
		if err := o.validate(merged); err != nil {
			return Entry{}, err
		}
	}
	set := m.loadOverrides()
	if o != nil {
		set[r.base.Name] = *o
	} else {
		delete(set, r.base.Name)
	}
	if err := m.saveOverrides(set); err != nil {
		return Entry{}, fmt.Errorf("save override: %w", err)
	}
	m.stopLocked(r)
	r.entry.Target, r.entry.Override = merged, o
	if !r.entry.Paused {
		m.startLocked(r)
	}
	slog.Info("target override changed", "target", r.base.Name, "reset", o == nil)
	return r.entry, nil
}

// Base returns the config.yaml version of a target, without its override.
func (m *Monitor) Base(name string) (config.Target, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.findLocked(name); r != nil && r.entry.Source == SourceConfig {
		return r.base, true
	}
	return config.Target{}, false
}
