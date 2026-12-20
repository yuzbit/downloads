package main

// Error reports to the release center, sent by the app itself (there is no feedback form): server errors (5xx)
// and an aria2 that won't start. File paths and anything that can sign in are removed first; the same error is
// sent at most once every 10 minutes and no more than 30 an hour. A "dev" build sends nothing.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	secretRe = regexp.MustCompile(`(?i)([?&](?:[a-z_-]*(?:token|secret|password|key|sig|signature|auth|apikey)|code|state|ticket|pw)=)[^&#\s"']+`)
	loginRe  = regexp.MustCompile(`(://)[^/@\s]+@`)
	pathRe   = regexp.MustCompile(`(^|[\s"'(=:])(/[^/\s"'():,][^\s"'():,]*)`) // not the // of a web address
	idRe     = regexp.MustCompile(`/[0-9a-fA-F-]{8,}|/\d+`)
)

// hide takes out sign-in values and file paths (they carry names); /api/ addresses stay, to tell which call failed
func hide(s string) string {
	s = loginRe.ReplaceAllString(secretRe.ReplaceAllString(s, "${1}***"), "$1")
	return pathRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := pathRe.FindStringSubmatch(m)
		if strings.HasPrefix(sub[2], "/api/") {
			return m
		}
		return sub[1] + "<path>"
	})
}

type reporter struct {
	c    *center
	mu   sync.Mutex
	sent map[string]time.Time
	hour []time.Time
}

func newReporter(c *center) *reporter { return &reporter{c: c, sent: map[string]time.Time{}} }

// add sends one error report in the background; wait makes it finish first (for errors the app exits on)
func (r *reporter) add(message, detail, url string, status int, wait bool) {
	if r == nil || !r.c.on() {
		return
	}
	message, detail = cut(hide(message), 500), cut(hide(detail), 2000)
	now := time.Now()
	r.mu.Lock()
	if t, ok := r.sent[message]; ok && now.Sub(t) < 10*time.Minute {
		r.mu.Unlock()
		return
	}
	keep := r.hour[:0]
	for _, t := range r.hour {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	r.hour = keep
	if len(r.hour) >= 30 {
		r.mu.Unlock()
		return
	}
	r.sent[message], r.hour = now, append(r.hour, now)
	r.mu.Unlock()

	body, _ := json.Marshal(map[string]any{
		"kind": "error", "message": message, "detail": detail, "url": url, "status": status,
		"version": version, "build": buildOf(version), "platform": centerPlat, "device": r.c.device,
	})
	send := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, centerURL+"/v1/"+centerApp+"/feedback", bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		if res, err := r.c.client.Do(req); err == nil {
			res.Body.Close()
		}
	}
	if wait {
		send()
	} else {
		go send()
	}
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// watch reports every server error except 503 (aria2 still starting); ids in the address become :id,
// so one broken call counts once
func (r *reporter) watch(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rec := &recorder{ResponseWriter: w}
		next.ServeHTTP(rec, req)
		if rec.status >= 500 && rec.status != http.StatusServiceUnavailable {
			p := idRe.ReplaceAllString(req.URL.Path, "/:id")
			var e struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(rec.body.Bytes(), &e)
			r.add(req.Method+" "+p+": "+e.Error, "", p, rec.status, false)
		}
	})
}

type recorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if r.status >= 500 && r.body.Len() < 2048 {
		r.body.Write(b)
	}
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *recorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(r.ResponseWriter).Hijack()
}
