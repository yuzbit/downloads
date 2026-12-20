package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHide(t *testing.T) {
	for in, want := range map[string]string{
		"open /host/mnt/pool1/Alice/Movies/x.mkv: no space": "open <path>: no space",
		"GET /api/tasks/:id: failed":                        "GET /api/tasks/:id: failed",
		"https://u:p@tracker.example/a?passkey=abc&x=1":     "https://tracker.example/a?passkey=***&x=1",
		"https://idx.example/api?apikey=s3cret&t=search":    "https://idx.example/api?apikey=***&t=search",
	} {
		if got := hide(in); got != want {
			t.Errorf("hide(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWatchSkipsDevAndCountsOnce(t *testing.T) {
	old := version
	defer func() { version = old }()
	r := newReporter(&center{client: http.DefaultClient})
	h := r.watch(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fail(w, 500, "boom") }))
	version = "dev"
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/tasks/123", nil))
	if len(r.sent) != 0 {
		t.Fatal("a dev build reported")
	}
	version = "0.1.0"
	r.c.client = &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})}
	for range 3 {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/tasks/123", nil))
	}
	if len(r.sent) != 1 || len(r.hour) != 1 {
		t.Fatalf("sent %v", r.sent)
	}
	for k := range r.sent {
		if !strings.HasPrefix(k, "GET /api/tasks/:id: boom") {
			t.Fatalf("message %q", k)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
