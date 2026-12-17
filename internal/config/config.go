package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Duration time.Duration

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	parsed, err := time.ParseDuration(value.Value)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", value.Value, err)
	}
	*d = Duration(parsed)
	return nil
}

func (d Duration) Std() time.Duration { return time.Duration(d) }

// MarshalJSON renders durations as Go duration strings ("30s"), matching YAML.
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duration must be a string like \"30s\": %w", err)
	}
	if s == "" {
		*d = 0
		return nil
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

type Config struct {
	Server       Server       `yaml:"server"`
	Telegram     Telegram     `yaml:"telegram"`
	Heartbeat    Heartbeat    `yaml:"heartbeat"`
	Storage      Storage      `yaml:"storage"`
	NetworkCheck NetworkCheck `yaml:"network_check"`
	Defaults     Defaults     `yaml:"defaults"`
	Targets      []Target     `yaml:"targets"`
}

type Server struct {
	Addr     string `yaml:"addr"`
	APIToken string `yaml:"api_token"` // Bearer for /api/stats; empty = open
	// UI serves the web interface at "/". Nil = on.
	UI *bool `yaml:"ui"`
	// TrustProxy reads the client IP from X-Forwarded-For / X-Real-IP
	// (login rate limiting). Enable only behind a reverse proxy.
	TrustProxy bool `yaml:"trust_proxy"`
}

// UIEnabled reports whether the web interface is served. Default on.
func (s Server) UIEnabled() bool { return s.UI == nil || *s.UI }

type Telegram struct {
	BotToken       string `yaml:"bot_token"`
	ChatID         string `yaml:"chat_id"`
	StartupNotify  *bool  `yaml:"startup_notify"`   // nil = true (send message on start)
	RequireOnStart bool   `yaml:"require_on_start"` // if true, failed startup notify exits
}

// StartupNotifyEnabled reports whether a Telegram message should be sent on start.
// Omitted config defaults to enabled.
func (t Telegram) StartupNotifyEnabled() bool {
	if t.StartupNotify == nil {
		return true
	}
	return *t.StartupNotify
}

type Heartbeat struct {
	URL      string   `yaml:"url"`
	Interval Duration `yaml:"interval"`
}

type Storage struct {
	Driver string `yaml:"driver"` // "sqlite" (default) or "postgres"
	Path   string `yaml:"path"`   // sqlite file path
	DSN    string `yaml:"dsn"`    // postgres connection string
	// Retention keeps per-check history (latency charts) this long. Default 30 days.
	Retention Duration `yaml:"retention"`
}

// NetworkCheck guards against false DOWN alerts when pingbot's own host
// loses connectivity: before a target is declared down, these URLs are
// probed, and if none answers the failure is not counted.
type NetworkCheck struct {
	Enabled *bool    `yaml:"enabled"` // nil = on
	URLs    []string `yaml:"urls"`
}

// IsEnabled reports whether the connectivity guard runs. Default on.
func (n NetworkCheck) IsEnabled() bool { return n.Enabled == nil || *n.Enabled }

// DefaultNetworkCheckURLs are probed when network_check.urls is empty.
// Telegram is contacted anyway; 1.1.1.1 is an independent second opinion.
var DefaultNetworkCheckURLs = []string{"https://api.telegram.org", "https://1.1.1.1"}

type Defaults struct {
	Interval      Duration `yaml:"interval"`
	Timeout       Duration `yaml:"timeout"`
	FailThreshold int      `yaml:"fail_threshold"`
	OkThreshold   int      `yaml:"ok_threshold"`
	// SSLWarnDays applies to https targets without their own value. Nil = 14, 0 = off.
	SSLWarnDays *int `yaml:"ssl_warn_days"`
	// RemindEvery repeats the DOWN alert while a target stays down. Nil = 6h, "0s" = off.
	RemindEvery *Duration `yaml:"remind_every"`
	// FlapThreshold state changes within FlapWindow mark a target as flapping:
	// one FLAPPING alert, then silence until it is stable again. 0 = off.
	FlapThreshold *int     `yaml:"flap_threshold"`
	FlapWindow    Duration `yaml:"flap_window"`
}

const (
	defaultSSLWarnDays   = 14
	defaultRemindEvery   = 6 * time.Hour
	defaultFlapThreshold = 6
	defaultFlapWindow    = time.Hour
	defaultRetention     = 30 * 24 * time.Hour
)

// Target is one monitored endpoint. YAML targets come from the config file;
// the same struct, as JSON, describes targets created in the web UI.
// Target types.
const (
	TypeHTTP = "http" // request a URL (default)
	TypeTCP  = "tcp"  // open a TCP connection to url = "host:port"
	TypePush = "push" // the monitored job calls pingbot's push URL every interval
)

type Target struct {
	Name string `yaml:"name" json:"name"`
	// Type is http (default), tcp or push.
	Type            string            `yaml:"type" json:"type,omitempty"`
	URL             string            `yaml:"url" json:"url"`
	Method          string            `yaml:"method" json:"method"`
	Headers         map[string]string `yaml:"headers" json:"headers,omitempty"`
	Body            string            `yaml:"body" json:"body,omitempty"`
	ExpectStatus    []int             `yaml:"expect_status" json:"expect_status"`
	FollowRedirects *bool             `yaml:"follow_redirects" json:"follow_redirects"` // nil = true, except expect_status has a 3xx
	Interval        Duration          `yaml:"interval" json:"interval"`
	Timeout         Duration          `yaml:"timeout" json:"timeout"`
	MaxLatencyMS    int               `yaml:"max_latency_ms" json:"max_latency_ms"`
	// SSLWarn is the configured ssl_warn_days; SSLWarnDays is the resolved value (0 = off).
	SSLWarn       *int      `yaml:"ssl_warn_days" json:"ssl_warn_days"`
	SSLWarnDays   int       `yaml:"-" json:"-"`
	FailThreshold int       `yaml:"fail_threshold" json:"fail_threshold"`
	OkThreshold   int       `yaml:"ok_threshold" json:"ok_threshold"`
	RemindEvery   *Duration `yaml:"remind_every" json:"remind_every,omitempty"`
	// HTTP content checks: the body must contain Keyword (or must not, with
	// KeywordAbsent), and the JSON value at JSONPath must equal JSONValue.
	Keyword       string `yaml:"keyword" json:"keyword,omitempty"`
	KeywordAbsent bool   `yaml:"keyword_absent" json:"keyword_absent,omitempty"`
	JSONPath      string `yaml:"json_path" json:"json_path,omitempty"`
	JSONValue     string `yaml:"json_value" json:"json_value,omitempty"`
	// PushToken is the secret part of a push target's URL (/api/push/<token>).
	PushToken string `yaml:"push_token" json:"push_token,omitempty"`
	// Resolved alerting policy (from the target or defaults).
	Remind     time.Duration `yaml:"-" json:"-"`
	FlapLimit  int           `yaml:"-" json:"-"`
	FlapWindow time.Duration `yaml:"-" json:"-"`
}

// FollowRedirectsEnabled reports whether checks should follow HTTP redirects.
// Unset defaults to true, unless expect_status contains a 3xx code.
func (t Target) FollowRedirectsEnabled() bool {
	if t.FollowRedirects != nil {
		return *t.FollowRedirects
	}
	return !hasRedirectStatus(t.ExpectStatus)
}

func hasRedirectStatus(codes []int) bool {
	for _, code := range codes {
		if code >= 300 && code < 400 {
			return true
		}
	}
	return false
}

func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	return Parse(raw)
}

// Parse expands ${VAR} references, decodes YAML, applies defaults and validates.
func Parse(raw []byte) (*Config, error) {
	expanded := ExpandEnv(string(raw), os.LookupEnv)

	var cfg Config
	if err := decodeStrict([]byte(expanded), &cfg); err != nil {
		return nil, err
	}

	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// decodeStrict rejects unknown keys, but only warns about them: failing on a
// key pingbot doesn't know would break existing configs on upgrade.
func decodeStrict(data []byte, cfg *Config) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	err := dec.Decode(cfg)
	if err == nil || errors.Is(err, io.EOF) {
		return nil
	}
	if strings.Contains(err.Error(), "not found in type") {
		slog.Warn("config has unknown fields (typo?), ignoring them", "error", err)
		*cfg = Config{}
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return fmt.Errorf("parse yaml: %w", err)
		}
		return nil
	}
	return fmt.Errorf("parse yaml: %w", err)
}

var envRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// ExpandEnv replaces ${NAME} with the variable's value. Unlike os.Expand it
// leaves every other "$" alone, so passwords and headers containing "$"
// survive. Unset variables become empty and are logged once each.
func ExpandEnv(s string, lookup func(string) (string, bool)) string {
	warned := map[string]bool{}
	lines := strings.SplitAfter(s, "\n")
	for i, line := range lines {
		// Comment lines are left alone: no expansion, no "unset" warnings
		// for commented-out examples.
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		lines[i] = envRef.ReplaceAllStringFunc(line, func(m string) string {
			name := envRef.FindStringSubmatch(m)[1]
			v, ok := lookup(name)
			if !ok && !warned[name] {
				warned[name] = true
				slog.Warn("config references an unset environment variable", "name", name)
			}
			return v
		})
	}
	return strings.Join(lines, "")
}

func (c *Config) applyDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = ":8080"
	}
	if c.Storage.Driver == "" {
		c.Storage.Driver = "sqlite"
	}
	if c.Storage.Driver == "sqlite" && c.Storage.Path == "" {
		c.Storage.Path = "data/pingbot.db"
	}
	if c.Storage.Retention == 0 {
		c.Storage.Retention = Duration(defaultRetention)
	}
	if len(c.NetworkCheck.URLs) == 0 {
		c.NetworkCheck.URLs = DefaultNetworkCheckURLs
	}
	if c.Heartbeat.URL != "" && c.Heartbeat.Interval == 0 {
		c.Heartbeat.Interval = Duration(60 * time.Second)
	}
	if c.Defaults.Interval == 0 {
		c.Defaults.Interval = Duration(30 * time.Second)
	}
	if c.Defaults.Timeout == 0 {
		c.Defaults.Timeout = Duration(5 * time.Second)
	}
	if c.Defaults.FailThreshold == 0 {
		c.Defaults.FailThreshold = 3
	}
	if c.Defaults.OkThreshold == 0 {
		c.Defaults.OkThreshold = 2
	}
	if c.Defaults.SSLWarnDays == nil {
		v := defaultSSLWarnDays
		c.Defaults.SSLWarnDays = &v
	}
	if c.Defaults.RemindEvery == nil {
		v := Duration(defaultRemindEvery)
		c.Defaults.RemindEvery = &v
	}
	if c.Defaults.FlapThreshold == nil {
		v := defaultFlapThreshold
		c.Defaults.FlapThreshold = &v
	}
	if c.Defaults.FlapWindow == 0 {
		c.Defaults.FlapWindow = Duration(defaultFlapWindow)
	}

	for i := range c.Targets {
		c.Defaults.Apply(&c.Targets[i])
	}
}

// Apply fills unset target fields from the defaults and resolves derived
// values. Used for YAML targets and for targets created in the web UI.
func (d Defaults) Apply(t *Target) {
	t.Type = strings.ToLower(strings.TrimSpace(t.Type))
	if t.Type == "" {
		t.Type = TypeHTTP
	}
	t.Method = strings.ToUpper(strings.TrimSpace(t.Method))
	if t.Method == "" {
		t.Method = "GET"
	}
	if len(t.ExpectStatus) == 0 {
		t.ExpectStatus = []int{200}
	}
	if t.FollowRedirects == nil {
		follow := !hasRedirectStatus(t.ExpectStatus)
		t.FollowRedirects = &follow
	}
	if t.Interval == 0 {
		t.Interval = d.Interval
	}
	if t.Timeout == 0 {
		t.Timeout = d.Timeout
	}
	if t.FailThreshold == 0 {
		t.FailThreshold = d.FailThreshold
	}
	if t.OkThreshold == 0 {
		t.OkThreshold = d.OkThreshold
	}

	switch {
	case t.SSLWarn != nil:
		t.SSLWarnDays = *t.SSLWarn
	case strings.HasPrefix(strings.ToLower(t.URL), "https://") && d.SSLWarnDays != nil:
		// Expiring certificates are the most common silent outage; warn by default.
		t.SSLWarnDays = *d.SSLWarnDays
	}

	switch {
	case t.RemindEvery != nil:
		t.Remind = t.RemindEvery.Std()
	case d.RemindEvery != nil:
		t.Remind = d.RemindEvery.Std()
	}
	if d.FlapThreshold != nil {
		t.FlapLimit = *d.FlapThreshold
	}
	t.FlapWindow = d.FlapWindow.Std()
}

func (c *Config) validate() error {
	switch c.Storage.Driver {
	case "sqlite":
	case "postgres":
		if c.Storage.DSN == "" {
			return fmt.Errorf("storage.dsn is required for postgres driver")
		}
	default:
		return fmt.Errorf("storage.driver must be \"sqlite\" or \"postgres\", got %q", c.Storage.Driver)
	}
	if c.Telegram.BotToken == "" {
		return fmt.Errorf("telegram.bot_token is required")
	}
	if c.Telegram.ChatID == "" {
		return fmt.Errorf("telegram.chat_id is required")
	}
	if c.Heartbeat.URL != "" {
		if err := checkHTTPURL(c.Heartbeat.URL); err != nil {
			return fmt.Errorf("heartbeat.url: %w", err)
		}
		if c.Heartbeat.Interval <= 0 {
			return fmt.Errorf("heartbeat.interval must be > 0")
		}
	}
	for _, u := range c.NetworkCheck.URLs {
		if err := checkHTTPURL(u); err != nil {
			return fmt.Errorf("network_check.urls: %w", err)
		}
	}
	if c.Defaults.Interval <= 0 || c.Defaults.Timeout <= 0 {
		return fmt.Errorf("defaults.interval and defaults.timeout must be > 0")
	}
	if c.Defaults.FailThreshold < 1 || c.Defaults.OkThreshold < 1 {
		return fmt.Errorf("defaults.fail_threshold and defaults.ok_threshold must be >= 1")
	}
	if *c.Defaults.SSLWarnDays < 0 {
		return fmt.Errorf("defaults.ssl_warn_days must be >= 0")
	}
	if c.Defaults.RemindEvery.Std() < 0 {
		return fmt.Errorf("defaults.remind_every must be >= 0")
	}
	if *c.Defaults.FlapThreshold < 0 {
		return fmt.Errorf("defaults.flap_threshold must be >= 0")
	}

	seen := make(map[string]bool, len(c.Targets))
	tokens := map[string]bool{}
	for _, t := range c.Targets {
		if err := ValidateTarget(t); err != nil {
			return err
		}
		if t.PushToken != "" {
			if tokens[t.PushToken] {
				return fmt.Errorf("target %q: push_token is used by another target", t.Name)
			}
			tokens[t.PushToken] = true
		}
		key := strings.ToLower(t.Name)
		if seen[key] {
			return fmt.Errorf("duplicate target name %q (names are case-insensitive)", t.Name)
		}
		seen[key] = true
	}
	return nil
}

// ValidateTarget checks one target after defaults were applied.
func ValidateTarget(t Target) error {
	name := strings.TrimSpace(t.Name)
	if name == "" {
		return fmt.Errorf("target name is required")
	}
	if name != t.Name {
		return fmt.Errorf("target %q: name must not start or end with spaces", t.Name)
	}
	if len(t.Name) > 100 {
		return fmt.Errorf("target %q: name is longer than 100 characters", t.Name)
	}
	if err := validateKind(t); err != nil {
		return fmt.Errorf("target %q: %w", t.Name, err)
	}
	if t.Interval <= 0 || t.Timeout <= 0 {
		return fmt.Errorf("target %q: interval and timeout must be > 0", t.Name)
	}
	if t.FailThreshold < 1 || t.OkThreshold < 1 {
		return fmt.Errorf("target %q: fail_threshold and ok_threshold must be >= 1", t.Name)
	}
	for _, code := range t.ExpectStatus {
		if code < 100 || code > 599 {
			return fmt.Errorf("target %q: expect_status code %d is not an HTTP status", t.Name, code)
		}
	}
	if t.MaxLatencyMS < 0 {
		return fmt.Errorf("target %q: max_latency_ms must be >= 0", t.Name)
	}
	if t.SSLWarnDays < 0 {
		return fmt.Errorf("target %q: ssl_warn_days must be >= 0", t.Name)
	}
	if t.SSLWarnDays > 0 && !strings.HasPrefix(strings.ToLower(t.URL), "https://") {
		return fmt.Errorf("target %q: ssl_warn_days requires an https url", t.Name)
	}
	if t.Remind < 0 {
		return fmt.Errorf("target %q: remind_every must be >= 0", t.Name)
	}
	return nil
}

// MinPushToken is the shortest accepted push token (it is the only secret).
const MinPushToken = 16

var pushTokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// validateKind checks the fields that depend on the target type.
func validateKind(t Target) error {
	httpOnly := t.Keyword != "" || t.KeywordAbsent || t.JSONPath != "" || t.JSONValue != "" || len(t.Headers) > 0 || t.Body != ""
	switch t.Type {
	case TypeHTTP, "":
		if t.URL == "" {
			return fmt.Errorf("url is required")
		}
		if err := checkHTTPURL(t.URL); err != nil {
			return err
		}
		if t.JSONValue != "" && t.JSONPath == "" {
			return fmt.Errorf("json_value needs json_path")
		}
		if t.KeywordAbsent && t.Keyword == "" {
			return fmt.Errorf("keyword_absent needs a keyword")
		}
		if len(t.Keyword) > 1000 || len(t.JSONPath) > 200 || len(t.JSONValue) > 1000 {
			return fmt.Errorf("keyword, json_path or json_value is too long")
		}
		if t.PushToken != "" {
			return fmt.Errorf("push_token is only for type: push")
		}
	case TypeTCP:
		if err := checkHostPort(t.URL); err != nil {
			return err
		}
		if httpOnly || t.PushToken != "" {
			return fmt.Errorf("headers, body, keyword and json checks are only for http targets")
		}
	case TypePush:
		if t.URL != "" {
			return fmt.Errorf("a push target has no url: the job calls pingbot")
		}
		if len(t.PushToken) < MinPushToken || !pushTokenRe.MatchString(t.PushToken) {
			return fmt.Errorf("push_token must be at least %d characters of A-Z, a-z, 0-9, _ or -", MinPushToken)
		}
		if httpOnly {
			return fmt.Errorf("headers, body, keyword and json checks are only for http targets")
		}
	default:
		return fmt.Errorf("unknown type %q (use http, tcp or push)", t.Type)
	}
	return nil
}

// checkHostPort accepts "host:port" for tcp targets.
func checkHostPort(raw string) error {
	host, port, err := net.SplitHostPort(raw)
	if err != nil || host == "" {
		return fmt.Errorf("url must be host:port for a tcp target, like db.example.com:5432")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("port must be 1-65535")
	}
	return nil
}

func checkHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("url must start with http:// or https://")
	}
	if u.Host == "" {
		return fmt.Errorf("url has no host")
	}
	return nil
}
