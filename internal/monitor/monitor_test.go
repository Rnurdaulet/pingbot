package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/checker"
	"github.com/Rnurdaulet/pingbot/internal/config"
	"github.com/Rnurdaulet/pingbot/internal/state"
)

type fakeStore struct {
	mu       sync.Mutex
	checks   map[string]int
	saved    map[string]config.Target
	settings map[string]string
}

func newFakeStore() *fakeStore {
	return &fakeStore{checks: map[string]int{}, saved: map[string]config.Target{}, settings: map[string]string{}}
}

func (f *fakeStore) RecordCheck(target string, _ time.Time, _ int, _ time.Duration, _ int, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks[target]++
	return nil
}
func (f *fakeStore) SaveUITarget(oldName string, t config.Target) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.saved, oldName)
	f.saved[t.Name] = t
	return nil
}
func (f *fakeStore) DeleteTargetData(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.saved, name)
	return nil
}
func (f *fakeStore) Setting(key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settings[key], nil
}
func (f *fakeStore) SetSetting(key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settings[key] = value
	return nil
}
func (f *fakeStore) count(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checks[name]
}

type nopStore struct{}

func (nopStore) SetStatus(string, string, time.Time) error            { return nil }
func (nopStore) OpenIncident(string, string, string, time.Time) error { return nil }
func (nopStore) CloseIncidents(string, time.Time) error               { return nil }

type nopNotifier struct{}

func (nopNotifier) SendMessage(state.Message) error { return nil }

func defaults() config.Defaults {
	return config.Defaults{Interval: config.Duration(time.Hour), Timeout: config.Duration(time.Second), FailThreshold: 1, OkThreshold: 1}
}

func setup(t *testing.T) (*Monitor, *fakeStore, string, context.CancelFunc) {
	return setupWith(t, newFakeStore())
}

// setupWith builds a monitor on an existing store, like a restart.
func setupWith(t *testing.T, fs *fakeStore) (*Monitor, *fakeStore, string, context.CancelFunc) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	mgr := state.NewManager(nopNotifier{}, nopStore{})
	m := New(ctx, defaults(), checker.New(), mgr, fs, nil)
	t.Cleanup(func() { cancel(); m.Wait(); mgr.Close() })
	return m, fs, srv.URL, cancel
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStartShadowAndOrder(t *testing.T) {
	m, fs, url, _ := setup(t)
	cfgT := config.Target{Name: "api", URL: url}
	defaults().Apply(&cfgT)
	m.Start([]config.Target{cfgT}, []config.Target{
		{Name: "zeta", URL: url}, {Name: "API", URL: url}, {Name: "alpha", URL: url}, {Name: "broken", URL: "ftp://x"},
	})
	var names []string
	for _, e := range m.List() {
		names = append(names, e.Target.Name+":"+e.Source)
	}
	want := []string{"api:config", "alpha:ui", "zeta:ui"}
	if len(names) != len(want) {
		t.Fatalf("list = %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("list = %v, want %v", names, want)
		}
	}
	waitFor(t, func() bool { return fs.count("api") > 0 && fs.count("alpha") > 0 })
}

func TestAddUpdateDeletePause(t *testing.T) {
	m, fs, url, _ := setup(t)
	m.Start(nil, nil)

	if _, err := m.Add(config.Target{Name: "web", URL: url, Interval: config.Duration(time.Second)}); err == nil {
		t.Fatal("interval below minimum accepted")
	}
	e, err := m.Add(config.Target{Name: " web ", URL: url})
	if err != nil {
		t.Fatal(err)
	}
	if e.Target.Name != "web" || e.Target.Method != "GET" {
		t.Fatalf("prepared target: %+v", e.Target)
	}
	waitFor(t, func() bool { return fs.count("web") > 0 })
	if _, err := m.Add(config.Target{Name: "WEB", URL: url}); err != ErrExists {
		t.Fatalf("duplicate: %v", err)
	}

	if _, err := m.SetPaused("web", true); err != nil {
		t.Fatal(err)
	}
	if fs.settings[pausedKey] != `["web"]` {
		t.Fatalf("paused setting = %q", fs.settings[pausedKey])
	}
	if _, err := m.Update("Web", config.Target{Name: "site", URL: url}); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Get("web"); ok {
		t.Fatal("old name still listed")
	}
	got, ok := m.Get("SITE")
	if !ok || !got.Paused {
		t.Fatalf("renamed target lost pause: %+v", got)
	}
	if fs.settings[pausedKey] != `["site"]` {
		t.Fatalf("paused setting after rename = %q", fs.settings[pausedKey])
	}
	if _, ok := fs.saved["site"]; !ok || len(fs.saved) != 1 {
		t.Fatalf("saved = %v", fs.saved)
	}

	before := fs.count("site")
	if _, err := m.SetPaused("site", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return fs.count("site") > before })

	if err := m.Delete("site"); err != nil {
		t.Fatal(err)
	}
	if len(m.List()) != 0 || len(fs.saved) != 0 || fs.settings[pausedKey] != "[]" {
		t.Fatalf("after delete: list=%v saved=%v paused=%q", m.List(), fs.saved, fs.settings[pausedKey])
	}
}

func TestConfigTargetsReadOnly(t *testing.T) {
	m, _, url, _ := setup(t)
	cfgT := config.Target{Name: "api", URL: url}
	defaults().Apply(&cfgT)
	m.Start([]config.Target{cfgT}, nil)
	if _, err := m.Update("api", config.Target{Name: "api", URL: url}); err != ErrReadOnly {
		t.Fatalf("update config target: %v", err)
	}
	if err := m.Delete("api"); err != ErrReadOnly {
		t.Fatalf("delete config target: %v", err)
	}
	if _, err := m.SetPaused("api", true); err != nil {
		t.Fatalf("pausing a config target should work: %v", err)
	}
}

func TestPausedRestoredOnStart(t *testing.T) {
	m, fs, url, _ := setup(t)
	fs.settings[pausedKey] = `["api"]`
	cfgT := config.Target{Name: "api", URL: url}
	defaults().Apply(&cfgT)
	m.Start([]config.Target{cfgT}, nil)
	if e, _ := m.Get("api"); !e.Paused {
		t.Fatal("pause not restored")
	}
	time.Sleep(100 * time.Millisecond)
	if fs.count("api") != 0 {
		t.Fatal("paused target was checked")
	}
}

func TestShutdownDoesNotRecordFailure(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(block); srv.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	mgr := state.NewManager(nopNotifier{}, nopStore{})
	defer mgr.Close()
	fs := newFakeStore()
	d := defaults()
	d.Timeout = config.Duration(10 * time.Second)
	m := New(ctx, d, checker.New(), mgr, fs, nil)
	target := config.Target{Name: "slow", URL: srv.URL}
	d.Apply(&target)
	m.Start([]config.Target{target}, nil)
	time.Sleep(100 * time.Millisecond) // the check is in flight
	cancel()
	m.Wait()
	if fs.count("slow") != 0 {
		t.Fatal("a check cancelled by shutdown was recorded")
	}
	for _, st := range mgr.Snapshot() {
		if st.Status == state.Down {
			t.Fatal("shutdown marked the target DOWN")
		}
	}
}

func TestOverrideConfigTarget(t *testing.T) {
	m, fs, url, _ := setup(t)
	cfgT := config.Target{Name: "api", URL: url}
	defaults().Apply(&cfgT)
	m.Start([]config.Target{cfgT}, nil)

	iv, fail := config.Duration(20*time.Second), 5
	e, err := m.SetOverride("API", &Override{Interval: &iv, FailThreshold: &fail})
	if err != nil {
		t.Fatal(err)
	}
	if e.Target.Interval != iv || e.Target.FailThreshold != 5 || e.Override == nil {
		t.Fatalf("override not applied: %+v", e)
	}
	if fs.settings[overridesKey] == "" {
		t.Fatal("override not saved")
	}
	if base, _ := m.Base("api"); base.Interval != cfgT.Interval {
		t.Fatalf("base changed: %v", base.Interval)
	}

	// Restored on the next start.
	m2, _, _, _ := setupWith(t, fs)
	m2.Start([]config.Target{cfgT}, nil)
	if e, _ := m2.Get("api"); e.Target.FailThreshold != 5 || e.Override == nil {
		t.Fatalf("override not restored: %+v", e)
	}

	// UI limits apply to overridden fields.
	tooFast := config.Duration(time.Second)
	if _, err := m.SetOverride("api", &Override{Interval: &tooFast}); err == nil {
		t.Fatal("1s interval accepted")
	}

	// Reset brings back the config values.
	e, err = m.SetOverride("api", nil)
	if err != nil || e.Override != nil || e.Target.FailThreshold != cfgT.FailThreshold {
		t.Fatalf("reset: %+v %v", e, err)
	}
}

func TestOverrideOnlyForConfigTargets(t *testing.T) {
	m, _, url, _ := setup(t)
	m.Start(nil, nil)
	if _, err := m.Add(config.Target{Name: "ui", URL: url}); err != nil {
		t.Fatal(err)
	}
	fail := 2
	if _, err := m.SetOverride("ui", &Override{FailThreshold: &fail}); err == nil {
		t.Fatal("override of a UI target accepted")
	}
}

func TestPushTarget(t *testing.T) {
	m, fs, _, _ := setup(t)
	tok := "push-token-0123456789"
	cfgT := config.Target{Name: "nightly", Type: config.TypePush, PushToken: tok,
		Interval: config.Duration(80 * time.Millisecond), Timeout: config.Duration(time.Second)}
	defaults().Apply(&cfgT)
	if err := config.ValidateTarget(cfgT); err != nil {
		t.Fatal(err)
	}
	m.Start([]config.Target{cfgT}, nil)

	// No push: missed intervals are recorded as failed checks.
	waitFor(t, func() bool { return fs.count("nightly") >= 1 })

	if _, err := m.Push("wrong-token-0123456789", false, ""); err != ErrUnknownPush {
		t.Fatalf("wrong token: %v", err)
	}
	before := fs.count("nightly")
	name, err := m.Push(tok, false, "")
	if err != nil || name != "nightly" {
		t.Fatalf("push: %q %v", name, err)
	}
	if fs.count("nightly") != before+1 {
		t.Fatal("push not recorded")
	}
	if _, r, _ := m.CheckNow(context.Background(), "nightly"); r.Status != checker.OK {
		t.Fatalf("check now right after a push: %v %q", r.Status, r.Err)
	}
}

func TestPushUITargetGetsToken(t *testing.T) {
	m, _, _, _ := setup(t)
	m.Start(nil, nil)
	e, err := m.Add(config.Target{Name: "job", Type: "push", Interval: config.Duration(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Target.PushToken) < config.MinPushToken {
		t.Fatalf("token not generated: %q", e.Target.PushToken)
	}
	// Switching to http drops the token.
	e, err = m.Update("job", config.Target{Name: "job", Type: "http", URL: "https://example.com", PushToken: e.Target.PushToken})
	if err != nil || e.Target.PushToken != "" {
		t.Fatalf("switch to http: %+v %v", e.Target.PushToken, err)
	}
}
