package state

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/checker"
)

func TestReminderWhileDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, n, _ := newTestManager()
		target := testTarget()
		target.Remind = time.Hour

		apply(m, target, fail(), fail(), fail()) // DOWN
		time.Sleep(30 * time.Minute)
		apply(m, target, fail()) // too early
		time.Sleep(31 * time.Minute)
		apply(m, target, fail()) // reminder
		apply(m, target, fail()) // not again
		m.Close()

		msgs := n.messages()
		if len(msgs) != 2 {
			t.Fatalf("want DOWN + 1 reminder, got %v", msgs)
		}
		if !strings.Contains(msgs[1], "still DOWN (for 1h 1m)") {
			t.Fatalf("unexpected reminder: %q", msgs[1])
		}
	})
}

func TestReminderAfterRestoreOfLongOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, n, _ := newTestManager()
		target := testTarget()
		target.Remind = 6 * time.Hour

		m.Restore("svc", Down, time.Now().Add(-41*24*time.Hour), "")
		apply(m, target, fail())
		m.Close()

		msgs := n.messages()
		if len(msgs) != 1 || !strings.Contains(msgs[0], "still DOWN (for 41d 0h)") {
			t.Fatalf("restored long outage must remind on first check, got %v", msgs)
		}
	})
}

func TestNoReminderWhenDisabled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, n, _ := newTestManager()
		target := testTarget() // Remind 0
		apply(m, target, fail(), fail(), fail())
		time.Sleep(48 * time.Hour)
		apply(m, target, fail())
		m.Close()
		if msgs := n.messages(); len(msgs) != 1 {
			t.Fatalf("remind_every 0 must not remind, got %v", msgs)
		}
	})
}

func TestDownToSlowIsOneMessage(t *testing.T) {
	m, n, s := newTestManager()
	target := testTarget()

	apply(m, target, fail(), fail(), fail(), slow(), slow())
	m.Close()

	msgs := n.messages()
	if len(msgs) != 2 {
		t.Fatalf("want DOWN + one recovery-but-slow message, got %v", msgs)
	}
	if !strings.Contains(msgs[1], "UP, but slow") || !strings.Contains(msgs[1], "down for") {
		t.Fatalf("unexpected message: %q", msgs[1])
	}
	if got := strings.Join(s.opened, ","); got != "down,degraded" {
		t.Fatalf("incidents opened = %s", got)
	}
}

func TestCertWarningIsNotCalledSlow(t *testing.T) {
	m, n, _ := newTestManager()
	target := testTarget()
	cert := checker.Result{Status: checker.Slow, Latency: 50 * time.Millisecond,
		Err: "ssl cert expires in 13d (2026-12-21)", Cause: checker.CauseSSL}

	apply(m, target, cert, cert, cert, ok(), ok())
	m.Close()

	msgs := n.messages()
	if len(msgs) != 2 {
		t.Fatalf("got %v", msgs)
	}
	if !strings.Contains(msgs[0], "CERT EXPIRING") || strings.Contains(msgs[0], "SLOW") {
		t.Fatalf("cert warning label: %q", msgs[0])
	}
	if !strings.Contains(msgs[1], "certificate renewed") || strings.Contains(msgs[1], "latency back") {
		t.Fatalf("cert recovery text: %q", msgs[1])
	}
}

func TestFlappingPausesAlertsThenReportsStable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, n, s := newTestManager()
		target := testTarget()
		target.FailThreshold, target.OkThreshold = 1, 1
		target.FlapLimit, target.FlapWindow = 4, time.Hour

		for range 5 { // down/up five times within minutes
			apply(m, target, fail())
			time.Sleep(time.Minute)
			apply(m, target, ok())
			time.Sleep(time.Minute)
		}
		before := len(n.messagesNow(m))

		time.Sleep(20 * time.Minute) // stable for > window/4
		apply(m, target, ok())
		m.Close()

		msgs := n.messages()
		var flapping, stable int
		for _, msg := range msgs {
			if strings.Contains(msg, "FLAPPING") {
				flapping++
			}
			if strings.Contains(msg, "stable again: UP") {
				stable++
			}
		}
		if flapping != 1 || stable != 1 {
			t.Fatalf("want one FLAPPING and one stable message, got %v", msgs)
		}
		if before != 4 { // 3 changes alerted, 4th triggers FLAPPING, rest silent
			t.Fatalf("alerts before stable = %d, want 4: %v", before, msgs)
		}
		if len(s.opened) != 5 {
			t.Fatalf("incidents must still be recorded while flapping, got %d", len(s.opened))
		}
	})
}

// messagesNow waits for the sender to drain what is queued.
func (f *fakeNotifier) messagesNow(m *Manager) []string {
	synctest.Wait()
	return f.messages()
}

type flakyNotifier struct {
	mu    sync.Mutex
	fails int
	err   error
	sent  []string
	tries int
}

func (f *flakyNotifier) SendMessage(msg Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tries++
	if f.fails > 0 {
		f.fails--
		return f.err
	}
	f.sent = append(f.sent, msg.Text)
	return nil
}

type permErr struct{}

func (permErr) Error() string   { return "telegram sendMessage status 400: bad request" }
func (permErr) Permanent() bool { return true }

func TestDeliveryRetriesUntilNetworkReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := &flakyNotifier{fails: 6, err: errors.New("dial tcp: lookup api.telegram.org: i/o timeout")}
		m := NewManager(n, &fakeStore{})
		apply(m, testTarget(), fail(), fail(), fail())
		time.Sleep(10 * time.Minute) // a long outage on pingbot's own host
		synctest.Wait()
		m.Close()

		if len(n.sent) != 1 || n.tries != 7 {
			t.Fatalf("alert must survive the outage: sent=%v tries=%d", n.sent, n.tries)
		}
	})
}

func TestDeliveryDropsPermanentErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := &flakyNotifier{fails: 1, err: permErr{}}
		m := NewManager(n, &fakeStore{})
		apply(m, testTarget(), fail(), fail(), fail(), ok(), ok())
		synctest.Wait()
		m.Close()

		if n.tries != 2 || len(n.sent) != 1 || !strings.Contains(n.sent[0], "UP") {
			t.Fatalf("permanent error must not block the queue: tries=%d sent=%v", n.tries, n.sent)
		}
	})
}

func TestSnapshotAndForget(t *testing.T) {
	m, _, _ := newTestManager()
	target := testTarget()
	apply(m, target, fail(), fail(), fail())

	snap := m.Snapshot()
	if len(snap) != 1 || snap[0].Status != Down || snap[0].Reason != "connection refused" || snap[0].LastCheck.IsZero() {
		t.Fatalf("snapshot = %+v", snap)
	}
	m.Forget("svc")
	if len(m.Snapshot()) != 0 {
		t.Fatal("forgotten target still in snapshot")
	}
	m.Close()
}

type muteStore struct {
	fakeStore
	until []time.Time
}

func (s *muteStore) SetMute(until time.Time) error { s.until = append(s.until, until); return nil }

func TestMutePersisted(t *testing.T) {
	s := &muteStore{}
	m := NewManager(&fakeNotifier{}, s)
	m.Mute(time.Hour)
	m.Unmute()
	m.Close()
	if len(s.until) != 2 || s.until[0].IsZero() || !s.until[1].IsZero() {
		t.Fatalf("mute not persisted: %v", s.until)
	}
}

func TestFormatDurationDays(t *testing.T) {
	if got := formatDuration(50 * time.Hour); got != "2d 2h" {
		t.Fatalf("got %q", got)
	}
}
