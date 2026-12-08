package checker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNetGuard(t *testing.T) {
	t.Parallel()

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden) // any HTTP answer means the network works
	}))
	defer up.Close()
	down := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	downURL := down.URL
	down.Close()

	if !NewNetGuard([]string{downURL, up.URL}).Online(context.Background()) {
		t.Fatal("one reachable url must mean online")
	}
	if NewNetGuard([]string{downURL}).Online(context.Background()) {
		t.Fatal("no reachable url must mean offline")
	}
	if !NewNetGuard(nil).Online(context.Background()) {
		t.Fatal("no urls configured must mean online")
	}
	var g *NetGuard
	if !g.Online(context.Background()) {
		t.Fatal("nil guard must mean online")
	}
}
