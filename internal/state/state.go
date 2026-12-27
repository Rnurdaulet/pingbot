package state

import (
	"errors"
	"fmt"
	"html"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/checker"
	"github.com/Rnurdaulet/pingbot/internal/config"
)

type Status string

const (
	Unknown  Status = "unknown"
	Up       Status = "up"
	Down     Status = "down"
	Degraded Status = "degraded"
)

type Store interface {
	SetStatus(target string, status string, at time.Time) error
	OpenIncident(target string, kind string, reason string, at time.Time) error
	CloseIncidents(target string, at time.Time) error
}

// MuteStore persists the mute deadline so a restart does not unmute.
// Optional: a Store that also implements it is used for that.
type MuteStore interface {
	SetMute(until time.Time) error
}

// PermanentError marks a delivery error that retrying cannot fix
// (e.g. Telegram rejecting the message). Such alerts are dropped at once.
type PermanentError interface {
	Permanent() bool
}

const (
	alertQueueSize  = 256
	maxAlertAge     = time.Hour // keep retrying an undelivered alert this long
	maxRetryBackoff = time.Minute
	flushTimeout    = 5 * time.Second // on Close, wait this long for the queue
	minStableFor    = 5 * time.Minute
)

type tracker struct {
	status    Status
	failCount int
	okCount   int
	slowCount int
	since     time.Time // when the current status began
	reason    string    // why down or degraded
	cause     string    // checker cause of a degraded status
	lastAlert time.Time // last DOWN/degraded alert or reminder

	changes  []time.Time // status changes within the flap window
	flapping bool

	last   checker.Result
	lastAt time.Time
}

// TargetState is a point-in-time view of one target for the web UI and API.
type TargetState struct {
	Name       string         `json:"name"`
	Status     Status         `json:"status"`
	Since      time.Time      `json:"since"`
	Reason     string         `json:"reason,omitempty"`
	Cause      string         `json:"cause,omitempty"`
	Flapping   bool           `json:"flapping"`
	LastCheck  time.Time      `json:"last_check"`
	LatencyMS  int64          `json:"latency_ms"`
	StatusCode int            `json:"status_code,omitempty"`
	LastError  string         `json:"last_error,omitempty"`
	LastResult checker.Status `json:"-"`
}

type queued struct {
	msg Message
	at  time.Time
}

type Manager struct {
	mu         sync.Mutex
	targets    map[string]*tracker
	notifier   Notifier
	store      Store
	alerts     chan queued
	done       chan struct{}
	quit       chan struct{}
	mutedUntil atomic.Int64 // unix nano; 0 = not muted
	suppressed bool         // an alert was dropped during the current mute
	muteTimer  *time.Timer
	closed     bool
	off        map[Kind]bool // alert types switched off in the UI
}

func NewManager(notifier Notifier, store Store) *Manager {
	m := &Manager{
		targets:  make(map[string]*tracker),
		notifier: notifier,
		store:    store,
		alerts:   make(chan queued, alertQueueSize),
		done:     make(chan struct{}),
		quit:     make(chan struct{}),
	}
	go m.senderLoop()
	return m
}

// senderLoop delivers alerts sequentially outside the state lock, so a
// slow Telegram API call never blocks status processing of other targets.
// A single goroutine preserves alert ordering (down before up).
func (m *Manager) senderLoop() {
	defer close(m.done)
	for q := range m.alerts {
		m.deliver(q)
	}
}

// deliver retries an alert with backoff until it is sent, rejected for good,
// older than maxAlertAge, or pingbot shuts down. A short network outage on
// pingbot's host therefore delays alerts instead of losing them.
func (m *Manager) deliver(q queued) {
	backoff := 2 * time.Second
	for {
		err := m.notifier.SendMessage(q.msg)
		if err == nil {
			slog.Info("alert sent", "alert", firstLine(q.msg.Text))
			return
		}
		var perm PermanentError
		if errors.As(err, &perm) && perm.Permanent() {
			slog.Error("alert rejected, dropping", "alert", firstLine(q.msg.Text), "error", err)
			return
		}
		if time.Since(q.at) > maxAlertAge {
			slog.Error("alert not delivered within 1h, dropping", "alert", firstLine(q.msg.Text), "error", err)
			return
		}
		slog.Warn("alert send failed, will retry", "alert", firstLine(q.msg.Text), "retry_in", backoff, "error", err)
		select {
		case <-time.After(backoff):
		case <-m.quit:
			slog.Error("alert not delivered before shutdown", "alert", firstLine(q.msg.Text), "error", err)
			return
		}
		backoff = min(backoff*2, maxRetryBackoff)
	}
}

// Close stops the mute timer, flushes queued alerts (up to flushTimeout),
// and stops the sender.
func (m *Manager) Close() {
	m.mu.Lock()
	m.stopMuteTimerLocked()
	m.closed = true
	m.mu.Unlock()

	close(m.alerts)
	select {
	case <-m.done:
	case <-time.After(flushTimeout):
		close(m.quit)
		<-m.done
	}
}

// Restore seeds a tracker before checks start.
// Down keeps downSince, degraded keeps slowSince, up is healthy.
// Any other status is ignored and the target stays unknown.
func (m *Manager) Restore(target string, status Status, since time.Time, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	switch status {
	case Down, Degraded, Up:
	default:
		return
	}
	// lastAlert = since: a target that has been down longer than remind_every
	// gets a reminder on the first check after a restart.
	tr := &tracker{status: status, since: since, lastAlert: since}
	if status != Up {
		tr.reason = reason
	}
	if status == Degraded {
		tr.cause = checker.CauseOf(reason)
	}
	m.targets[target] = tr
}

// SetAlertKinds switches alert types on or off. Kinds not in the map stay on.
func (m *Manager) SetAlertKinds(on map[Kind]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.off = map[Kind]bool{}
	for k, v := range on {
		if !v {
			m.off[k] = true
		}
	}
}

// RestoreMute re-applies a persisted mute deadline after a restart.
func (m *Manager) RestoreMute(until time.Time) {
	d := time.Until(until)
	if d <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setMuteLocked(until, d)
}

// Forget drops a target that was deleted, so it disappears from snapshots.
func (m *Manager) Forget(target string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.targets, target)
}

// Snapshot returns the current state of every known target, sorted by name.
func (m *Manager) Snapshot() []TargetState {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]TargetState, 0, len(m.targets))
	for name, tr := range m.targets {
		out = append(out, TargetState{
			Name:       name,
			Status:     tr.status,
			Since:      tr.since,
			Reason:     tr.reason,
			Cause:      tr.cause,
			Flapping:   tr.flapping,
			LastCheck:  tr.lastAt,
			LatencyMS:  tr.last.Latency.Milliseconds(),
			StatusCode: tr.last.StatusCode,
			LastError:  tr.last.Err,
			LastResult: tr.last.Status,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (m *Manager) Apply(t config.Target, r checker.Result) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	tr, ok := m.targets[t.Name]
	if !ok {
		tr = &tracker{status: Unknown, since: now}
		m.targets[t.Name] = tr
	}
	tr.last, tr.lastAt = r, now

	switch r.Status {
	case checker.Fail:
		tr.failCount++
		tr.okCount = 0
		tr.slowCount = 0
		if tr.status != Down && tr.failCount >= t.FailThreshold {
			m.transitionDown(t, tr, r, now)
		} else if tr.status == Down {
			tr.reason = r.Err
		}

	case checker.Slow:
		tr.slowCount++
		tr.okCount = 0
		tr.failCount = 0
		switch tr.status {
		case Down:
			if tr.slowCount >= t.OkThreshold {
				m.transitionDegraded(t, tr, r, now)
			}
		case Up, Unknown:
			if tr.slowCount >= t.FailThreshold {
				m.transitionDegraded(t, tr, r, now)
			}
		case Degraded:
			// Keep the text current: days left on a cert go down.
			tr.reason, tr.cause = degradedReason(t, r), r.Cause
		}

	case checker.OK:
		tr.okCount++
		tr.failCount = 0
		tr.slowCount = 0
		switch tr.status {
		case Down, Degraded:
			if tr.okCount >= t.OkThreshold {
				m.transitionUp(t, tr, r, now)
			}
		case Unknown:
			tr.status = Up
			tr.since = now
			m.persistStatus(t.Name, Up)
			m.closeIncidents(t.Name)
		}
	}

	m.checkFlapEndLocked(t, tr, now)
	m.remindLocked(t, tr, now)
}

func (m *Manager) transitionDown(t config.Target, tr *tracker, r checker.Result, now time.Time) {
	wasUnknown := tr.status == Unknown
	tr.status = Down
	tr.since = now
	tr.reason = r.Err
	tr.cause = ""
	tr.lastAlert = now

	m.persistStatus(t.Name, Down)
	m.closeIncidents(t.Name)
	if err := m.store.OpenIncident(t.Name, string(Down), r.Err, now); err != nil {
		slog.Error("store open incident", "target", t.Name, "error", err)
	}
	slog.Info("target down", "target", t.Name, "reason", r.Err)

	msg := fmt.Sprintf("🔴 <b>%s</b> DOWN\n%s", html.EscapeString(t.Name), html.EscapeString(r.Err))
	if wasUnknown {
		msg += "\n(first check after startup)"
	}
	m.notifyChange(t, tr, now, Message{Text: msg, HTML: true, Buttons: downButtons(t.Name), Kind: KindDown})
}

// transitionUp handles recovery from down or degraded.
func (m *Manager) transitionUp(t config.Target, tr *tracker, r checker.Result, now time.Time) {
	from, lasted := tr.status, now.Sub(tr.since).Round(time.Second)
	cause := tr.cause
	tr.status = Up
	tr.since = now
	tr.reason, tr.cause = "", ""

	m.persistStatus(t.Name, Up)
	m.closeIncidents(t.Name)
	slog.Info("target up", "target", t.Name, "was", from, "for", lasted)

	name := html.EscapeString(t.Name)
	var text string
	kind := KindSlow
	switch {
	case from == Down:
		kind = KindUp
		text = fmt.Sprintf("🟢 <b>%s</b> UP\ndown for %s\nlatency %dms", name, formatDuration(lasted), r.Latency.Milliseconds())
	case cause == checker.CauseSSL:
		kind = KindCert
		text = fmt.Sprintf("🟢 <b>%s</b> OK\ncertificate renewed (warning lasted %s)", name, formatDuration(lasted))
	default:
		text = fmt.Sprintf("🟢 <b>%s</b> OK\nlatency back to normal: %dms (was slow for %s)", name, r.Latency.Milliseconds(), formatDuration(lasted))
	}
	m.notifyChange(t, tr, now, Message{Text: text, HTML: true, Kind: kind})
}

// transitionDegraded handles up/unknown → degraded and down → degraded.
// From down it is a single message (it used to be "UP" followed by "SLOW").
func (m *Manager) transitionDegraded(t config.Target, tr *tracker, r checker.Result, now time.Time) {
	from, lasted := tr.status, now.Sub(tr.since).Round(time.Second)
	reason := degradedReason(t, r)
	tr.status = Degraded
	tr.since = now
	tr.reason, tr.cause = reason, r.Cause
	tr.lastAlert = now

	m.persistStatus(t.Name, Degraded)
	m.closeIncidents(t.Name)
	if err := m.store.OpenIncident(t.Name, string(Degraded), reason, now); err != nil {
		slog.Error("store open incident", "target", t.Name, "error", err)
	}
	slog.Info("target degraded", "target", t.Name, "reason", reason)

	text := fmt.Sprintf("🟡 <b>%s</b> %s\n%s", html.EscapeString(t.Name), degradedLabel(r.Cause), html.EscapeString(reason))
	kind := degradedKind(r.Cause)
	if from == Down {
		kind = KindUp // it is a recovery first
		text = fmt.Sprintf("🟡 <b>%s</b> UP, but %s\ndown for %s\n%s", html.EscapeString(t.Name),
			strings.ToLower(degradedLabel(r.Cause)), formatDuration(lasted), html.EscapeString(reason))
	}
	m.notifyChange(t, tr, now, Message{Text: text, HTML: true, Kind: kind})
}

func degradedKind(cause string) Kind {
	if cause == checker.CauseSSL {
		return KindCert
	}
	return KindSlow
}

func degradedReason(t config.Target, r checker.Result) string {
	if r.Err != "" {
		return r.Err
	}
	return fmt.Sprintf("latency %dms > %dms", r.Latency.Milliseconds(), t.MaxLatencyMS)
}

func degradedLabel(cause string) string {
	if cause == checker.CauseSSL {
		return "CERT EXPIRING"
	}
	return "SLOW"
}

// notifyChange records a status change for flap detection, then sends msg
// unless the target is flapping.
func (m *Manager) notifyChange(t config.Target, tr *tracker, now time.Time, msg Message) {
	if t.FlapLimit > 0 && t.FlapWindow > 0 {
		tr.changes = append(tr.changes, now)
		cut := 0
		for cut < len(tr.changes) && now.Sub(tr.changes[cut]) > t.FlapWindow {
			cut++
		}
		tr.changes = tr.changes[cut:]

		if tr.flapping {
			return
		}
		if len(tr.changes) >= t.FlapLimit {
			tr.flapping = true
			slog.Warn("target flapping, pausing its alerts", "target", t.Name, "changes", len(tr.changes))
			m.notify(Message{
				Text: fmt.Sprintf("🟠 <b>%s</b> FLAPPING\n%d status changes in %s, now %s.\nUp/down alerts for it are paused until it is stable for %s.",
					html.EscapeString(t.Name), len(tr.changes), formatDuration(t.FlapWindow), tr.status, formatDuration(stableFor(t))),
				HTML:    true,
				Buttons: downButtons(t.Name),
				Kind:    KindFlap,
			})
			return
		}
	}
	m.notify(msg)
}

func stableFor(t config.Target) time.Duration {
	return max(t.FlapWindow/4, minStableFor)
}

// checkFlapEndLocked ends flapping once the target kept one status long enough.
func (m *Manager) checkFlapEndLocked(t config.Target, tr *tracker, now time.Time) {
	if !tr.flapping || now.Sub(tr.since) < stableFor(t) {
		return
	}
	tr.flapping = false
	tr.changes = nil
	tr.lastAlert = now
	slog.Info("target stable again", "target", t.Name, "status", tr.status)

	emoji := map[Status]string{Up: "🟢", Down: "🔴", Degraded: "🟡"}[tr.status]
	text := fmt.Sprintf("%s <b>%s</b> stable again: %s for %s", emoji, html.EscapeString(t.Name),
		strings.ToUpper(string(tr.status)), formatDuration(now.Sub(tr.since)))
	if tr.reason != "" {
		text += "\n" + html.EscapeString(tr.reason)
	}
	msg := Message{Text: text, HTML: true, Kind: KindFlap}
	if tr.status == Down {
		msg.Buttons = downButtons(t.Name)
	}
	m.notify(msg)
}

// remindLocked repeats the alert for a target that stays down or degraded,
// so a single message lost in a busy chat does not hide a long outage.
func (m *Manager) remindLocked(t config.Target, tr *tracker, now time.Time) {
	if t.Remind <= 0 || tr.flapping || (tr.status != Down && tr.status != Degraded) {
		return
	}
	if now.Sub(tr.lastAlert) < t.Remind {
		return
	}
	tr.lastAlert = now

	name := html.EscapeString(t.Name)
	lasted := formatDuration(now.Sub(tr.since))
	msg := Message{HTML: true, Kind: KindRemind}
	if tr.status == Down {
		msg.Text = fmt.Sprintf("🔴 <b>%s</b> still DOWN (for %s)\n%s", name, lasted, html.EscapeString(tr.reason))
		msg.Buttons = downButtons(t.Name)
	} else {
		msg.Text = fmt.Sprintf("🟡 <b>%s</b> still %s (for %s)\n%s", name, degradedLabel(tr.cause), lasted, html.EscapeString(tr.reason))
	}
	slog.Info("reminder", "target", t.Name, "status", tr.status, "for", lasted)
	m.notify(msg)
}

// downButtons builds inline actions for a DOWN alert.
// Callback payloads must stay ≤64 bytes (Telegram limit).
func downButtons(target string) [][]Button {
	row := []Button{{Label: "Mute 1h", Data: "m:1h"}}
	checkData := "c:" + target
	if len(checkData) <= 64 {
		row = append([]Button{{Label: "Check", Data: checkData}}, row...)
	}
	return [][]Button{row}
}

func (m *Manager) persistStatus(target string, s Status) {
	if err := m.store.SetStatus(target, string(s), time.Now()); err != nil {
		slog.Error("store set status", "target", target, "error", err)
	}
}

func (m *Manager) closeIncidents(target string) {
	if err := m.store.CloseIncidents(target, time.Now()); err != nil {
		slog.Error("store close incidents", "target", target, "error", err)
	}
}

// Mute suppresses Telegram alerts until now+d. Status and incidents still update.
// Alerts dropped while muted are summarized once when the mute ends.
func (m *Manager) Mute(d time.Duration) time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()

	until := time.Now().Add(d)
	m.setMuteLocked(until, d)
	m.persistMute(until)
	return until
}

func (m *Manager) setMuteLocked(until time.Time, d time.Duration) {
	deadline := until.UnixNano()
	m.mutedUntil.Store(deadline)
	m.stopMuteTimerLocked()
	m.muteTimer = time.AfterFunc(d, func() { m.onMuteDeadline(deadline) })
}

// Unmute resumes alerts. If any were suppressed, one summary is queued.
func (m *Manager) Unmute() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mutedUntil.Store(0)
	m.stopMuteTimerLocked()
	m.persistMute(time.Time{})
	m.flushSuppressedLocked()
}

func (m *Manager) persistMute(until time.Time) {
	ms, ok := m.store.(MuteStore)
	if !ok {
		return
	}
	if err := ms.SetMute(until); err != nil {
		slog.Error("store set mute", "error", err)
	}
}

func (m *Manager) onMuteDeadline(deadline int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mutedUntil.Load() != deadline {
		return
	}
	m.mutedUntil.Store(0)
	// Already running; don't Stop from inside the callback.
	m.muteTimer = nil
	m.flushSuppressedLocked()
}

func (m *Manager) stopMuteTimerLocked() {
	if m.muteTimer != nil {
		m.muteTimer.Stop()
		m.muteTimer = nil
	}
}

// flushSuppressedLocked queues one summary when an alert was dropped.
// Caller holds m.mu. A newer mute (mutedUntil still set) keeps the flag.
func (m *Manager) flushSuppressedLocked() {
	if m.closed || !m.suppressed || m.muted() {
		return
	}
	m.suppressed = false
	m.enqueueLocked(m.muteSummaryLocked())
}

func (m *Manager) muteSummaryLocked() Message {
	names := make([]string, 0, len(m.targets))
	for name, tr := range m.targets {
		if tr.status == Down || tr.status == Degraded {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	var b strings.Builder
	b.WriteString("🔔 mute ended")
	if len(names) == 0 {
		b.WriteString("\nall targets up")
	} else {
		for _, name := range names {
			tr := m.targets[name]
			switch tr.status {
			case Down:
				fmt.Fprintf(&b, "\n🔴 <b>%s</b> down for %s",
					html.EscapeString(name), formatDuration(time.Since(tr.since)))
			case Degraded:
				fmt.Fprintf(&b, "\n🟡 <b>%s</b> %s for %s",
					html.EscapeString(name), strings.ToLower(degradedLabel(tr.cause)), formatDuration(time.Since(tr.since)))
			}
		}
	}
	return Message{Text: b.String(), HTML: true}
}

// MuteInfo returns the mute deadline when alerts are currently suppressed.
func (m *Manager) MuteInfo() (until time.Time, muted bool) {
	nanos := m.mutedUntil.Load()
	if nanos == 0 {
		return time.Time{}, false
	}
	until = time.Unix(0, nanos)
	if time.Now().After(until) {
		return time.Time{}, false
	}
	return until, true
}

func (m *Manager) muted() bool {
	_, ok := m.MuteInfo()
	return ok
}

// notify delivers an alert, or remembers that it was dropped while muted.
// Caller holds m.mu.
func (m *Manager) notify(msg Message) {
	if msg.Kind != "" && m.off[msg.Kind] {
		slog.Info("alert type switched off, not sent", "kind", msg.Kind, "alert", firstLine(msg.Text))
		return
	}
	if m.muted() {
		m.suppressed = true
		slog.Info("alert suppressed (muted)", "alert", firstLine(msg.Text))
		return
	}
	m.enqueueLocked(msg)
}

// enqueueLocked queues an alert. Caller holds m.mu.
// After Close the send is skipped so a late timer cannot panic.
func (m *Manager) enqueueLocked(msg Message) {
	if m.closed {
		return
	}
	select {
	case m.alerts <- queued{msg: msg, at: time.Now()}:
	default:
		slog.Error("alert queue full, dropping alert", "alert", firstLine(msg.Text))
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func formatDuration(d time.Duration) string {
	d = d.Round(time.Second)
	days := d / (24 * time.Hour)
	h := (d % (24 * time.Hour)) / time.Hour
	mnt := (d % time.Hour) / time.Minute
	s := (d % time.Minute) / time.Second
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, mnt)
	case mnt > 0:
		return fmt.Sprintf("%dm %ds", mnt, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}
