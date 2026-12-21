package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The image's HEALTHCHECK exits with what healthcheck returns.
func TestHealthcheck(t *testing.T) {
	t.Parallel()
	serve := func(status int) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" {
				t.Errorf("asked for %s", r.URL.Path)
			}
			w.WriteHeader(status)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	for _, c := range []struct {
		name, listen string
		want         int
	}{
		{"200", serve(200).Listener.Addr().String(), 0},
		{"500", serve(500).Listener.Addr().String(), 1},
		{"bad listen address", "8080", 1},
		{"nothing listening", "127.0.0.1:1", 1},
	} {
		if got := healthcheck(c.listen); got != c.want {
			t.Errorf("%s: healthcheck(%q) = %d, want %d", c.name, c.listen, got, c.want)
		}
	}
}
