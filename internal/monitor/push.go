package monitor

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/checker"
	"github.com/Rnurdaulet/pingbot/internal/config"
)

// ErrUnknownPush is returned for a push to a token no target has.
var ErrUnknownPush = errors.New("unknown push token")

// newPushToken returns 24 random bytes, URL-safe.
func newPushToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// runPush watches a push target: every interval without a push is a failed
// check, so fail_threshold missed intervals raise DOWN.
func (m *Monitor) runPush(ctx context.Context, r *runner, t config.Target) {
	ticker := time.NewTicker(t.Interval.Std())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if since := m.sinceLastPush(r); since > t.Interval.Std() {
				res := checker.Result{Status: checker.Fail, Err: "no push for " + since.Round(time.Second).String()}
				m.record(t, res)
			}
		}
	}
}

// sinceLastPush is the time since the last push, or since checks started.
func (m *Monitor) sinceLastPush(r *runner) time.Duration {
	m.mu.Lock()
	last := r.lastPush
	if last.IsZero() || r.started.After(last) {
		last = r.started
	}
	m.mu.Unlock()
	return time.Since(last)
}

// Push records a call to a push URL. down marks a failure reported by the
// job itself, with msg as the reason. A paused target ignores pushes.
func (m *Monitor) Push(token string, down bool, msg string) (string, error) {
	m.mu.Lock()
	var r *runner
	for _, cand := range m.targets {
		tok := cand.entry.Target.PushToken
		if cand.entry.Target.Type == config.TypePush && tok != "" &&
			subtle.ConstantTimeCompare([]byte(tok), []byte(token)) == 1 {
			r = cand
			break
		}
	}
	if r == nil {
		m.mu.Unlock()
		return "", ErrUnknownPush
	}
	t, paused := r.entry.Target, r.entry.Paused
	if !paused {
		r.lastPush = time.Now()
	}
	m.mu.Unlock()
	if paused {
		return t.Name, nil
	}

	res := checker.Result{Status: checker.OK}
	if down {
		res = checker.Result{Status: checker.Fail, Err: "reported down"}
		if msg = strings.TrimSpace(msg); msg != "" {
			res.Err = "reported down: " + truncate(msg, 200)
		}
	}
	m.record(t, res)
	slog.Debug("push received", "target", t.Name, "down", down)
	return t.Name, nil
}

// pushResult is what "Check now" shows for a push target.
func (m *Monitor) pushResult(name string) checker.Result {
	m.mu.Lock()
	r := m.findLocked(name)
	m.mu.Unlock()
	if r == nil {
		return checker.Result{Status: checker.Fail, Err: "target not found"}
	}
	since := m.sinceLastPush(r)
	if since > r.entry.Target.Interval.Std() {
		return checker.Result{Status: checker.Fail, Err: "no push for " + since.Round(time.Second).String()}
	}
	return checker.Result{Status: checker.OK}
}

// pushTokenTakenLocked reports whether another target uses token.
func (m *Monitor) pushTokenTakenLocked(token string, self *runner) bool {
	for _, r := range m.targets {
		if r != self && r.entry.Target.PushToken == token {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
