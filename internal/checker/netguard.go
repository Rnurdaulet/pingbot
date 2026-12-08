package checker

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// NetGuard tells whether pingbot's own host can reach the internet. When a
// target fails, the guard is consulted before the failure counts: if none of
// its URLs answers, the problem is on our side and no DOWN is recorded.
type NetGuard struct {
	urls   []string
	client *http.Client
	ttl    time.Duration

	mu        sync.Mutex
	checkedAt time.Time
	online    bool
	probing   chan struct{} // non-nil while a probe runs
}

// NewNetGuard returns a guard over urls; with no urls it always reports online.
func NewNetGuard(urls []string) *NetGuard {
	return &NetGuard{
		urls:   urls,
		client: &http.Client{Timeout: 5 * time.Second},
		ttl:    30 * time.Second,
		online: true,
	}
}

// Online probes at most once per ttl; concurrent callers share one probe.
func (g *NetGuard) Online(ctx context.Context) bool {
	if g == nil || len(g.urls) == 0 {
		return true
	}
	g.mu.Lock()
	if time.Since(g.checkedAt) < g.ttl {
		online := g.online
		g.mu.Unlock()
		return online
	}
	if g.probing != nil {
		wait := g.probing
		g.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
		}
		g.mu.Lock()
		online := g.online
		g.mu.Unlock()
		return online
	}
	g.probing = make(chan struct{})
	g.mu.Unlock()

	online := g.probe(ctx)

	g.mu.Lock()
	if online != g.online {
		if online {
			slog.Info("network is back, target failures count again")
		} else {
			slog.Warn("pingbot host looks offline, ignoring target failures", "probed", len(g.urls))
		}
	}
	g.online, g.checkedAt = online, time.Now()
	close(g.probing)
	g.probing = nil
	g.mu.Unlock()
	return online
}

// probe reports true as soon as any URL gives any HTTP response.
func (g *NetGuard) probe(ctx context.Context) bool {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan bool, len(g.urls))
	for _, u := range g.urls {
		go func() {
			req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
			if err != nil {
				results <- false
				return
			}
			resp, err := g.client.Do(req)
			if err != nil {
				results <- false
				return
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
			_ = resp.Body.Close()
			results <- true
		}()
	}
	for range g.urls {
		if <-results {
			return true
		}
	}
	return false
}
