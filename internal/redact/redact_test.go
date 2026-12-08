package redact

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

const token = "1234567890:AAH9xQ-very-secret-token-value-123"

func TestURL(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"https://api.example.com/health?token=abc#frag":    "https://api.example.com/health",
		"https://user:pass@example.com/":                   "https://***@example.com/",
		"https://hc-ping.com/5b4c2a7e-1234-4cde-9abc-0fe1": "https://hc-ping.com/***",
		"https://api.telegram.org/bot" + token + "/getMe":  "https://api.telegram.org/***/getMe",
		"not a url":           "***",
		"https://example.com": "https://example.com",
	}
	for in, want := range tests {
		if got := URL(in); got != want {
			t.Errorf("URL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestErrorRedactsURLError(t *testing.T) {
	t.Parallel()
	inner := errors.New("dial tcp: i/o timeout")
	ue := &url.Error{Op: "Get", URL: "https://api.example.com/health?key=s3cret", Err: inner}

	got := Error(ue)
	if strings.Contains(got, "s3cret") {
		t.Fatalf("secret leaked: %q", got)
	}
	if want := "Get https://api.example.com/health: dial tcp: i/o timeout"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	wrapped := fmt.Errorf("telegram sendMessage: %w", &url.Error{
		Op: "Post", URL: "https://api.telegram.org/bot" + token + "/sendMessage", Err: inner,
	})
	got = Error(wrapped)
	if strings.Contains(got, token) {
		t.Fatalf("token leaked: %q", got)
	}
	if !strings.HasPrefix(got, "telegram sendMessage: Post ") {
		t.Fatalf("context lost: %q", got)
	}
}

func TestTextMasksToken(t *testing.T) {
	t.Parallel()
	got := Text(`Get "https://api.telegram.org/bot` + token + `/getUpdates?offset=1": EOF`)
	if strings.Contains(got, token) {
		t.Fatalf("token leaked: %q", got)
	}
	if Error(nil) != "" {
		t.Fatal("nil error must render empty")
	}
}
