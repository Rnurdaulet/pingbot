// Package redact strips secrets from URLs and error text before they reach
// logs, Telegram alerts, the database or the web UI.
package redact

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// botToken matches a Telegram bot token, with or without the "bot" prefix
// used in API paths (https://api.telegram.org/bot<token>/method).
var botToken = regexp.MustCompile(`\d{5,}:[A-Za-z0-9_-]{30,}`)

// URL drops credentials, query and fragment, and masks long path segments,
// which are often tokens or UUIDs (e.g. healthchecks.io ping URLs).
// Unparsable input is fully masked.
func URL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "***"
	}
	// Built by hand: url.URL.String would percent-encode the "***" masks.
	var b strings.Builder
	b.WriteString(u.Scheme + "://")
	if u.User != nil {
		b.WriteString("***@")
	}
	b.WriteString(u.Host)
	if u.Path != "" && u.Path != "/" {
		parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
		for i, p := range parts {
			if len(p) >= 16 || botToken.MatchString(p) {
				parts[i] = "***"
			}
		}
		b.WriteString("/" + strings.Join(parts, "/"))
	} else {
		b.WriteString(u.Path)
	}
	return b.String()
}

// Error renders err without the request URL secrets. *url.Error (what
// net/http returns) is rebuilt from its op, a redacted URL and the inner
// error; any bot token left in the text is masked as a last resort.
func Error(err error) string {
	if err == nil {
		return ""
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		inner := Error(ue.Err)
		msg := ue.Op + " " + URL(ue.URL) + ": " + inner
		// Keep any context wrapped around the *url.Error (e.g. "telegram sendMessage: ...").
		if full := err.Error(); full != ue.Error() {
			if prefix, ok := strings.CutSuffix(full, ue.Error()); ok {
				msg = prefix + msg
			}
		}
		return Text(msg)
	}
	return Text(err.Error())
}

// Wrap returns err with a redacted message that still unwraps to the
// original, so errors.Is(err, context.Canceled) keeps working.
func Wrap(err error) error {
	if err == nil {
		return nil
	}
	return &redacted{msg: Error(err), err: err}
}

type redacted struct {
	msg string
	err error
}

func (r *redacted) Error() string { return r.msg }
func (r *redacted) Unwrap() error { return r.err }

// Text masks bot tokens anywhere in s.
func Text(s string) string {
	return botToken.ReplaceAllString(s, "***")
}
