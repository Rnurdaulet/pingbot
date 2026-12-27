package checker

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/config"
	"github.com/Rnurdaulet/pingbot/internal/redact"
)

type Status int

const (
	OK Status = iota
	Slow
	Fail
)

// Causes of a Slow (degraded) result.
const (
	CauseLatency = "latency"
	CauseSSL     = "ssl"
)

// CauseOf derives the cause from a stored incident reason: the database keeps
// only the text. Every certificate reason starts with sslReasonPrefix.
func CauseOf(reason string) string {
	if strings.HasPrefix(reason, sslReasonPrefix) {
		return CauseSSL
	}
	return CauseLatency
}

const sslReasonPrefix = "ssl cert "

type Result struct {
	Status     Status
	Latency    time.Duration
	StatusCode int
	Err        string
	Cause      string // why Slow: CauseLatency or CauseSSL
}

type Checker struct {
	client     *http.Client
	noRedirect *http.Client
	now        func() time.Time
}

func New() *Checker {
	// No client timeout: each request is bounded by the target's own timeout
	// via its context, so timeouts above 30s work.
	client := &http.Client{}
	return &Checker{
		client:     client,
		noRedirect: clientWithoutRedirects(client),
		now:        time.Now,
	}
}

// clientWithoutRedirects stops at the first response so a 3xx can match.
// The TLS cert is then that of the configured URL.
func clientWithoutRedirects(base *http.Client) *http.Client {
	c := *base
	c.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &c
}

func (c *Checker) clientFor(t config.Target) *http.Client {
	if t.FollowRedirectsEnabled() {
		return c.client
	}
	if c.noRedirect == nil {
		return clientWithoutRedirects(c.client)
	}
	return c.noRedirect
}

func (c *Checker) Check(ctx context.Context, t config.Target) Result {
	ctx, cancel := context.WithTimeout(ctx, t.Timeout.Std())
	defer cancel()

	switch t.Type {
	case config.TypeTCP:
		return c.checkTCP(ctx, t)
	case config.TypePush:
		// Push targets are judged by the monitor from incoming pushes.
		return Result{Status: Fail, Err: "push targets are not polled"}
	}

	var body io.Reader
	if t.Body != "" {
		body = strings.NewReader(t.Body)
	}

	req, err := http.NewRequestWithContext(ctx, t.Method, t.URL, body)
	if err != nil {
		return Result{Status: Fail, Err: "build request: " + redact.Error(err)}
	}
	for k, v := range t.Headers {
		req.Header.Set(k, v)
	}

	start := time.Now()
	resp, err := c.clientFor(t).Do(req)
	latency := time.Since(start)
	if err != nil {
		// net/http errors embed the full URL; keep query tokens out of alerts and the DB.
		return Result{Status: Fail, Latency: latency, Err: redact.Error(err)}
	}
	defer resp.Body.Close()
	var content []byte
	if needsBody(t) {
		content, err = io.ReadAll(io.LimitReader(resp.Body, maxContentBody))
		if err != nil {
			return Result{Status: Fail, Latency: latency, StatusCode: resp.StatusCode, Err: "read body: " + redact.Error(err)}
		}
	}
	// Drain so the connection can be reused.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))

	if !slices.Contains(t.ExpectStatus, resp.StatusCode) {
		return Result{
			Status:     Fail,
			Latency:    latency,
			StatusCode: resp.StatusCode,
			Err:        fmt.Sprintf("unexpected status %d", resp.StatusCode),
		}
	}

	if msg := checkContent(t, content); msg != "" {
		return Result{Status: Fail, Latency: latency, StatusCode: resp.StatusCode, Err: msg}
	}

	if certErr := c.checkSSL(t, resp); certErr != nil {
		return Result{
			Status:     certErr.status,
			Latency:    latency,
			StatusCode: resp.StatusCode,
			Err:        certErr.err,
			Cause:      CauseSSL,
		}
	}

	if t.MaxLatencyMS > 0 && latency > time.Duration(t.MaxLatencyMS)*time.Millisecond {
		return Result{Status: Slow, Latency: latency, StatusCode: resp.StatusCode, Cause: CauseLatency}
	}

	return Result{Status: OK, Latency: latency, StatusCode: resp.StatusCode}
}

type sslResult struct {
	status Status
	err    string
}

func (c *Checker) checkSSL(t config.Target, resp *http.Response) *sslResult {
	if t.SSLWarnDays <= 0 {
		return nil
	}
	// ssl_warn_days is on by default for https targets; a redirect to plain
	// http leaves nothing to inspect, which is not a failure in itself.
	if resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return nil
	}

	now := c.now()
	notAfter := resp.TLS.PeerCertificates[0].NotAfter
	if !notAfter.After(now) {
		return &sslResult{
			status: Fail,
			err:    fmt.Sprintf(sslReasonPrefix+"expired (%s)", notAfter.UTC().Format("2006-01-02")),
		}
	}

	warnUntil := now.Add(time.Duration(t.SSLWarnDays) * 24 * time.Hour)
	if !notAfter.After(warnUntil) {
		remaining := notAfter.Sub(now)
		days := int(remaining.Hours() / 24)
		if days < 1 {
			return &sslResult{
				status: Slow,
				err:    fmt.Sprintf(sslReasonPrefix+"expires in <1d (%s)", notAfter.UTC().Format("2006-01-02")),
			}
		}
		return &sslResult{
			status: Slow,
			err:    fmt.Sprintf(sslReasonPrefix+"expires in %dd (%s)", days, notAfter.UTC().Format("2006-01-02")),
		}
	}
	return nil
}
