package checker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/config"
	"github.com/Rnurdaulet/pingbot/internal/redact"
)

// maxContentBody is how much of a response is read for keyword and JSON
// checks. Larger bodies are cut; a keyword after the cut is not found.
const maxContentBody = 1 << 20

func needsBody(t config.Target) bool { return t.Keyword != "" || t.JSONPath != "" }

// checkContent runs the keyword and JSON checks on a response body. The
// body itself never goes into the error: it may hold private data.
func checkContent(t config.Target, body []byte) string {
	if t.Keyword != "" {
		found := bytes.Contains(body, []byte(t.Keyword))
		if found && t.KeywordAbsent {
			return fmt.Sprintf("keyword %q found", short(t.Keyword))
		}
		if !found && !t.KeywordAbsent {
			return fmt.Sprintf("keyword %q not found", short(t.Keyword))
		}
	}
	if t.JSONPath != "" {
		var doc any
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if err := dec.Decode(&doc); err != nil {
			return "response is not JSON"
		}
		v, ok := jsonLookup(doc, t.JSONPath)
		if !ok {
			return fmt.Sprintf("json %s not found", short(t.JSONPath))
		}
		got := jsonString(v)
		if t.JSONValue != "" && got != t.JSONValue {
			return fmt.Sprintf("json %s = %q, want %q", short(t.JSONPath), short(got), short(t.JSONValue))
		}
	}
	return ""
}

// jsonLookup follows a dotted path: "status", "data.items.0.state".
// A leading "$." is accepted for people used to JSONPath.
func jsonLookup(doc any, path string) (any, bool) {
	path = strings.TrimPrefix(strings.TrimPrefix(path, "$"), ".")
	cur := doc
	if path == "" {
		return cur, true
	}
	for _, key := range strings.Split(path, ".") {
		switch node := cur.(type) {
		case map[string]any:
			v, ok := node[key]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(node) {
				return nil, false
			}
			cur = node[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

// jsonString renders a JSON value the way it is compared: strings bare,
// numbers and booleans as written, null as "null", objects as JSON.
func jsonString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func short(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:57]) + "..."
	}
	return s
}

// checkTCP opens and closes a TCP connection to host:port.
func (c *Checker) checkTCP(ctx context.Context, t config.Target) Result {
	var d net.Dialer
	start := time.Now()
	conn, err := d.DialContext(ctx, "tcp", t.URL)
	latency := time.Since(start)
	if err != nil {
		return Result{Status: Fail, Latency: latency, Err: redact.Error(err)}
	}
	_ = conn.Close()
	if t.MaxLatencyMS > 0 && latency > time.Duration(t.MaxLatencyMS)*time.Millisecond {
		return Result{Status: Slow, Latency: latency, Cause: CauseLatency}
	}
	return Result{Status: OK, Latency: latency}
}
