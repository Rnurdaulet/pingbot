package telegram

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Health is what the web UI shows about the Telegram connection.
type Health struct {
	// Status is "ok", "warning" (alerts work, bot commands don't),
	// "error" (alerts cannot be delivered) or "unknown" (no call yet).
	Status string `json:"status"`
	// Problem is a short explanation with a fix; Error is the raw (redacted) error.
	Problem  string    `json:"problem,omitempty"`
	Error    string    `json:"error,omitempty"`
	ErrorAt  time.Time `json:"error_at,omitzero"`
	LastSent time.Time `json:"last_sent,omitzero"`
}

type outcome struct {
	okAt, errAt time.Time
	err         string
	problem     string
	fatal       bool // the bot cannot send anything (bad token, wrong chat)
}

func (o *outcome) record(err error, now time.Time) {
	if err == nil {
		o.okAt = now
		return
	}
	o.errAt = now
	o.err = err.Error() // API errors are already redacted
	o.problem, o.fatal = describe(err)
}

// describe turns common Bot API errors into a short explanation with a fix.
func describe(err error) (problem string, fatal bool) {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return "Telegram is unreachable from this server.", false
	}
	var body struct {
		Description string `json:"description"`
	}
	_ = json.Unmarshal([]byte(apiErr.Body), &body)
	desc := strings.ToLower(body.Description)
	switch {
	case apiErr.Status == http.StatusUnauthorized || apiErr.Status == http.StatusNotFound:
		return "Telegram rejected the bot token. Check telegram.bot_token.", true
	case apiErr.Status == http.StatusConflict:
		return "Another process is using this bot token, so bot commands are not received here.", false
	case strings.Contains(desc, "chat not found"):
		return "Chat not found. Check telegram.chat_id and that the bot was added to the chat.", true
	case apiErr.Status == http.StatusForbidden:
		return "The bot cannot write to the chat: it was blocked or removed. Add it back.", true
	case apiErr.Status == http.StatusTooManyRequests:
		return "Telegram is rate limiting the bot.", false
	case apiErr.Status >= 500:
		return "Telegram is having problems on its side.", false
	}
	return "Telegram returned an error.", false
}

func (o outcome) failing() bool { return !o.errAt.IsZero() && o.errAt.After(o.okAt) }

type healthTracker struct {
	mu   sync.Mutex
	send outcome // sendMessage
	poll outcome // getUpdates and other calls
}

func (h *healthTracker) record(method string, err error) {
	now := time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	if method == "sendMessage" {
		h.send.record(err, now)
	} else {
		h.poll.record(err, now)
	}
}

// Health reports the state of the Telegram connection.
func (c *Client) Health() Health {
	h := &c.health
	h.mu.Lock()
	defer h.mu.Unlock()
	out := Health{Status: "unknown", LastSent: h.send.okAt}
	switch {
	case h.send.failing():
		out.Status, out.Problem, out.Error, out.ErrorAt = "error", h.send.problem, h.send.err, h.send.errAt
	case h.poll.failing():
		out.Status, out.Problem, out.Error, out.ErrorAt = "warning", h.poll.problem, h.poll.err, h.poll.errAt
		if h.poll.fatal { // a bad token breaks alerts too, even before one is sent
			out.Status = "error"
		}
	case !h.send.okAt.IsZero() || !h.poll.okAt.IsZero():
		out.Status = "ok"
	}
	return out
}
