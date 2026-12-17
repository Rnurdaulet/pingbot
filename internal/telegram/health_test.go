package telegram

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// healthServer answers every Bot API call with the status and body in reply.
func healthServer(t *testing.T, reply *atomic.Value) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := reply.Load().([2]string)
		code, _ := strconv.Atoi(resp[0])
		w.WriteHeader(code)
		_, _ = w.Write([]byte(resp[1]))
	}))
	t.Cleanup(srv.Close)
	c := New("123:secret-token", "42")
	c.baseURL = srv.URL
	c.sleep = func(time.Duration) {}
	return c
}

func TestHealth(t *testing.T) {
	var reply atomic.Value
	c := healthServer(t, &reply)

	if got := c.Health().Status; got != "unknown" {
		t.Fatalf("fresh client: status %q, want unknown", got)
	}

	reply.Store([2]string{"200", `{"ok":true,"result":[]}`})
	if _, err := c.GetUpdates(context.Background(), 0, 0); err != nil {
		t.Fatal(err)
	}
	if h := c.Health(); h.Status != "ok" || !h.LastSent.IsZero() {
		t.Fatalf("after poll: %+v, want ok with no last_sent", h)
	}

	// 409 on polling: alerts still work, commands don't.
	reply.Store([2]string{"409", `{"ok":false,"description":"Conflict: terminated by other getUpdates request"}`})
	_, _ = c.GetUpdates(context.Background(), 0, 0)
	if h := c.Health(); h.Status != "warning" || h.Code != "conflict" || !strings.Contains(h.Problem, "Another process") {
		t.Fatalf("after 409: %+v", h)
	}

	// A sent alert does not hide a failing poll.
	reply.Store([2]string{"200", `{"ok":true}`})
	if err := c.Send("hi"); err != nil {
		t.Fatal(err)
	}
	if h := c.Health(); h.Status != "warning" || h.LastSent.IsZero() {
		t.Fatalf("after send: %+v", h)
	}

	// A failed alert is an error and says how to fix it; no token in output.
	reply.Store([2]string{"400", `{"ok":false,"description":"Bad Request: chat not found"}`})
	_ = c.Send("hi")
	h := c.Health()
	if h.Status != "error" || h.Code != "chat_not_found" || !strings.Contains(h.Problem, "chat_id") {
		t.Fatalf("after chat not found: %+v", h)
	}
	if strings.Contains(h.Error+h.Problem, "secret-token") {
		t.Fatalf("token leaked: %+v", h)
	}
}

func TestHealthBadTokenIsError(t *testing.T) {
	var reply atomic.Value
	c := healthServer(t, &reply)
	reply.Store([2]string{"401", `{"ok":false,"error_code":401,"description":"Unauthorized"}`})
	_, _ = c.GetUpdates(context.Background(), 0, 0)
	if h := c.Health(); h.Status != "error" || h.Code != "bad_token" || !strings.Contains(h.Problem, "bot_token") {
		t.Fatalf("bad token: %+v, want error about bot_token", h)
	}
}

func TestHealthIgnoresCancelledPoll(t *testing.T) {
	var reply atomic.Value
	c := healthServer(t, &reply)
	reply.Store([2]string{"200", `{"ok":true,"result":[]}`})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = c.GetUpdates(ctx, 0, 0)
	if got := c.Health().Status; got != "unknown" {
		t.Fatalf("cancelled poll changed status to %q", got)
	}
}
