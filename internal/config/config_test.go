package config

import (
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestStartupNotifyEnabled(t *testing.T) {
	t.Parallel()

	if !(Telegram{}).StartupNotifyEnabled() {
		t.Fatal("omitted startup_notify should default to true")
	}

	off := false
	if (Telegram{StartupNotify: &off}).StartupNotifyEnabled() {
		t.Fatal("startup_notify: false should disable")
	}

	on := true
	if !(Telegram{StartupNotify: &on}).StartupNotifyEnabled() {
		t.Fatal("startup_notify: true should enable")
	}
}

func TestValidateSSLWarnDays(t *testing.T) {
	t.Parallel()

	base := func(url string, days int) Config {
		return Config{
			Telegram: Telegram{BotToken: "t", ChatID: "1"},
			Storage:  Storage{Driver: "sqlite", Path: "data/pingbot.db"},
			Targets: []Target{{
				Name:    "t1",
				URL:     url,
				SSLWarn: &days,
			}},
		}
	}

	cfg := base("https://example.com/health", 14)
	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		t.Fatalf("https + ssl_warn_days: %v", err)
	}

	cfg = base("http://example.com/health", 14)
	cfg.applyDefaults()
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("expected https error, got %v", err)
	}

	cfg = base("https://example.com/health", -1)
	cfg.applyDefaults()
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "ssl_warn_days") {
		t.Fatalf("expected ssl_warn_days error, got %v", err)
	}
}

func TestFollowRedirectsDefaults(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status []int
		set    bool
		value  bool
		want   bool
	}{
		{name: "unset with 3xx", status: []int{301}, want: false},
		{name: "unset with 200", status: []int{200}, want: true},
		{name: "unset with 200 and 301", status: []int{200, 301}, want: false},
		{name: "unset empty expect_status", want: true},
		{name: "explicit false wins", status: []int{200}, set: true, value: false, want: false},
		{name: "explicit true wins", status: []int{301}, set: true, value: true, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			target := Target{Name: "t", URL: "https://example.com", ExpectStatus: tt.status}
			if tt.set {
				v := tt.value
				target.FollowRedirects = &v
			}
			cfg := Config{Targets: []Target{target}}
			cfg.applyDefaults()

			got := cfg.Targets[0]
			if got.FollowRedirects == nil {
				t.Fatal("follow_redirects not resolved")
			}
			if *got.FollowRedirects != tt.want || got.FollowRedirectsEnabled() != tt.want {
				t.Fatalf("got %v want %v", *got.FollowRedirects, tt.want)
			}
		})
	}

	// Two targets in one pass: pointers must not alias the loop variable.
	cfg := Config{Targets: []Target{
		{ExpectStatus: []int{301}},
		{ExpectStatus: []int{200}},
	}}
	cfg.applyDefaults()
	if cfg.Targets[0].FollowRedirectsEnabled() || !cfg.Targets[1].FollowRedirectsEnabled() {
		t.Fatalf("got %v %v", cfg.Targets[0].FollowRedirectsEnabled(), cfg.Targets[1].FollowRedirectsEnabled())
	}
}

func TestFollowRedirectsYAML(t *testing.T) {
	t.Parallel()

	raw := []byte(`
targets:
  - name: redir
    url: https://example.com/old
    expect_status: [301]
  - name: ok
    url: https://example.com/health
  - name: forced
    url: https://example.com/old
    expect_status: [301]
    follow_redirects: true
`)
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg.applyDefaults()

	if cfg.Targets[0].FollowRedirectsEnabled() {
		t.Fatal("unset 3xx should not follow")
	}
	if !cfg.Targets[1].FollowRedirectsEnabled() {
		t.Fatal("unset 200 should follow")
	}
	if !cfg.Targets[2].FollowRedirectsEnabled() {
		t.Fatal("explicit true should follow")
	}
}

func TestExpandEnvOnlyBraces(t *testing.T) {
	t.Parallel()
	env := map[string]string{"TOKEN": "abc"}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }

	tests := map[string]string{
		"Bearer ${TOKEN}":                      "Bearer abc",
		"pa$$word $HOME $1":                    "pa$$word $HOME $1",
		"${MISSING}x":                          "x",
		"${not-a-var} ${TOKEN":                 "${not-a-var} ${TOKEN",
		"a: ${TOKEN}\n  # dsn: ${TOKEN}\nb: 1": "a: abc\n  # dsn: ${TOKEN}\nb: 1",
	}
	for in, want := range tests {
		if got := ExpandEnv(in, lookup); got != want {
			t.Errorf("ExpandEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

const minimalYAML = `
telegram: {bot_token: t, chat_id: "1"}
targets:
  - name: a
    url: https://example.com/
`

func TestParseDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte(minimalYAML))
	if err != nil {
		t.Fatal(err)
	}
	tg := cfg.Targets[0]
	if tg.SSLWarnDays != 14 {
		t.Errorf("https target ssl_warn_days = %d, want default 14", tg.SSLWarnDays)
	}
	if tg.Remind != 6*time.Hour {
		t.Errorf("remind = %s, want 6h", tg.Remind)
	}
	if tg.FlapLimit != 6 || tg.FlapWindow != time.Hour {
		t.Errorf("flap = %d/%s", tg.FlapLimit, tg.FlapWindow)
	}
	if !cfg.NetworkCheck.IsEnabled() || len(cfg.NetworkCheck.URLs) == 0 {
		t.Error("network check should be on with default urls")
	}
	if !cfg.Server.UIEnabled() {
		t.Error("ui should default on")
	}
}

func TestParseOptOuts(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte(`
telegram: {bot_token: t, chat_id: "1"}
defaults: {remind_every: 0s, flap_threshold: 0, ssl_warn_days: 0}
targets:
  - {name: a, url: "https://example.com/"}
  - {name: b, url: "http://example.com/", method: post}
  - {name: c, url: "https://example.com/", ssl_warn_days: 30, remind_every: 1h}
`))
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := cfg.Targets[0], cfg.Targets[1], cfg.Targets[2]
	if a.SSLWarnDays != 0 || a.Remind != 0 || a.FlapLimit != 0 {
		t.Errorf("opt-outs ignored: %+v", a)
	}
	if b.SSLWarnDays != 0 || b.Method != "POST" {
		t.Errorf("http target: ssl=%d method=%s", b.SSLWarnDays, b.Method)
	}
	if c.SSLWarnDays != 30 || c.Remind != time.Hour {
		t.Errorf("per-target overrides: ssl=%d remind=%s", c.SSLWarnDays, c.Remind)
	}
}

func TestParseUnknownFieldWarnsButLoads(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte(minimalYAML + "    expect_satus: [201]\n"))
	if err != nil {
		t.Fatalf("unknown field must not fail: %v", err)
	}
	if got := cfg.Targets[0].ExpectStatus; len(got) != 1 || got[0] != 200 {
		t.Fatalf("expect_status = %v", got)
	}
	if _, err := Parse([]byte("targets: [")); err == nil {
		t.Fatal("broken yaml must fail")
	}
}

func TestValidateTargetErrors(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"url: ftp://example.com/": "http:// or https://",
		"url: https://":           "no host",
		"url: https://example.com/\n    fail_threshold: -1":  "fail_threshold",
		"url: https://example.com/\n    expect_status: [99]": "expect_status",
		"url: https://example.com/\n    max_latency_ms: -5":  "max_latency_ms",
		"url: https://example.com/\n    interval: -1s":       "interval",
	}
	for body, want := range tests {
		_, err := Parse([]byte("telegram: {bot_token: t, chat_id: \"1\"}\ntargets:\n  - name: a\n    " + body + "\n"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want error containing %q", body, err, want)
		}
	}

	_, err := Parse([]byte(minimalYAML + "  - name: A\n    url: https://example.org/\n"))
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("case-insensitive duplicate: %v", err)
	}
}

func TestValidateTargetTypes(t *testing.T) {
	base := func(mod func(*Target)) Target {
		tg := Target{Name: "x", Interval: Duration(time.Minute), Timeout: Duration(time.Second), FailThreshold: 1, OkThreshold: 1}
		mod(&tg)
		Defaults{}.Apply(&tg)
		return tg
	}
	ok := []Target{
		base(func(t *Target) { t.URL = "https://a.example"; t.Keyword = "ok" }),
		base(func(t *Target) { t.URL = "https://a.example"; t.JSONPath = "status"; t.JSONValue = "ok" }),
		base(func(t *Target) { t.Type = "TCP"; t.URL = "db.internal:5432" }),
		base(func(t *Target) { t.Type = "tcp"; t.URL = "[::1]:22" }),
		base(func(t *Target) { t.Type = "push"; t.PushToken = "abcdefghijklmnop" }),
	}
	for i, tg := range ok {
		if err := ValidateTarget(tg); err != nil {
			t.Errorf("ok[%d]: %v", i, err)
		}
	}
	bad := map[string]Target{
		"json_value without path": base(func(t *Target) { t.URL = "https://a.example"; t.JSONValue = "ok" }),
		"keyword_absent alone":    base(func(t *Target) { t.URL = "https://a.example"; t.KeywordAbsent = true }),
		"tcp without port":        base(func(t *Target) { t.Type = "tcp"; t.URL = "db.internal" }),
		"tcp bad port":            base(func(t *Target) { t.Type = "tcp"; t.URL = "db:99999" }),
		"tcp with keyword":        base(func(t *Target) { t.Type = "tcp"; t.URL = "db:5432"; t.Keyword = "x" }),
		"push short token":        base(func(t *Target) { t.Type = "push"; t.PushToken = "short" }),
		"push with url":           base(func(t *Target) { t.Type = "push"; t.PushToken = "abcdefghijklmnop"; t.URL = "https://a" }),
		"http with push token":    base(func(t *Target) { t.URL = "https://a.example"; t.PushToken = "abcdefghijklmnop" }),
		"unknown type":            base(func(t *Target) { t.Type = "ping"; t.URL = "a" }),
	}
	for name, tg := range bad {
		if err := ValidateTarget(tg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
