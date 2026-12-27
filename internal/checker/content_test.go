package checker

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/config"
)

func httpTarget(url string) config.Target {
	t := config.Target{Name: "t", URL: url, Interval: config.Duration(time.Minute), Timeout: config.Duration(2 * time.Second)}
	config.Defaults{}.Apply(&t)
	t.FailThreshold, t.OkThreshold = 1, 1
	return t
}

func TestContentChecks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json" {
			_, _ = w.Write([]byte(`{"status":"ok","db":{"up":true,"lag":3},"items":[{"state":"ready"}],"secret":"s3cr3t"}`))
			return
		}
		_, _ = w.Write([]byte("<html>All systems go. secret=s3cr3t</html>"))
	}))
	defer srv.Close()

	tests := []struct {
		name    string
		mod     func(*config.Target)
		path    string
		wantErr string // "" = OK
	}{
		{"keyword found", func(t *config.Target) { t.Keyword = "systems go" }, "/", ""},
		{"keyword missing", func(t *config.Target) { t.Keyword = "maintenance" }, "/", `keyword "maintenance" not found`},
		{"keyword must be absent", func(t *config.Target) { t.Keyword = "systems go"; t.KeywordAbsent = true }, "/", `keyword "systems go" found`},
		{"keyword absent ok", func(t *config.Target) { t.Keyword = "error"; t.KeywordAbsent = true }, "/", ""},
		{"json string", func(t *config.Target) { t.JSONPath = "status"; t.JSONValue = "ok" }, "/json", ""},
		{"json dollar prefix", func(t *config.Target) { t.JSONPath = "$.status"; t.JSONValue = "ok" }, "/json", ""},
		{"json bool", func(t *config.Target) { t.JSONPath = "db.up"; t.JSONValue = "true" }, "/json", ""},
		{"json number", func(t *config.Target) { t.JSONPath = "db.lag"; t.JSONValue = "3" }, "/json", ""},
		{"json array", func(t *config.Target) { t.JSONPath = "items.0.state"; t.JSONValue = "ready" }, "/json", ""},
		{"json exists only", func(t *config.Target) { t.JSONPath = "db" }, "/json", ""},
		{"json wrong value", func(t *config.Target) { t.JSONPath = "status"; t.JSONValue = "down" }, "/json", `json status = "ok", want "down"`},
		{"json missing path", func(t *config.Target) { t.JSONPath = "nope.x" }, "/json", "json nope.x not found"},
		{"not json", func(t *config.Target) { t.JSONPath = "status" }, "/", "response is not JSON"},
	}
	c := New()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tg := httpTarget(srv.URL + tt.path)
			tt.mod(&tg)
			if err := config.ValidateTarget(tg); err != nil {
				t.Fatalf("invalid target: %v", err)
			}
			r := c.Check(context.Background(), tg)
			if tt.wantErr == "" {
				if r.Status != OK {
					t.Fatalf("want OK, got %v %q", r.Status, r.Err)
				}
				return
			}
			if r.Status != Fail || r.Err != tt.wantErr {
				t.Fatalf("want Fail %q, got %v %q", tt.wantErr, r.Status, r.Err)
			}
			if strings.Contains(r.Err, "s3cr3t") {
				t.Fatal("response body leaked into the error")
			}
		})
	}
}

func TestCheckTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	addr := ln.Addr().String()

	tg := config.Target{Name: "db", Type: config.TypeTCP, URL: addr, Interval: config.Duration(time.Minute), Timeout: config.Duration(time.Second)}
	config.Defaults{}.Apply(&tg)
	tg.FailThreshold, tg.OkThreshold = 1, 1
	if err := config.ValidateTarget(tg); err != nil {
		t.Fatal(err)
	}
	if r := New().Check(context.Background(), tg); r.Status != OK {
		t.Fatalf("open port: %v %q", r.Status, r.Err)
	}
	_ = ln.Close()
	if r := New().Check(context.Background(), tg); r.Status != Fail || r.Err == "" {
		t.Fatalf("closed port: %v %q", r.Status, r.Err)
	}
}
