package main

// The release center (up.yuzbit.com): which version is newest, and how many copies are running.
// Release images carry their version (go build -ldflags "-X main.version=0.1.0"); a local build is "dev"
// and talks to nobody.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var version = "dev"

const (
	centerURL  = "https://up.yuzbit.com"
	centerApp  = "download"
	centerKey  = "Q78fRO50Ei63pOnjixkw1XsEx3rEa5EaR6/afNyfh70="
	centerPlat = "image"
)

// buildOf is the release number of a version: 0.1.2 is 1002, "dev" is 0
func buildOf(v string) int {
	var a, b, c int
	if n, _ := fmt.Sscanf(strings.TrimPrefix(v, "v"), "%d.%d.%d", &a, &b, &c); n != 3 {
		return 0
	}
	return a*1_000_000 + b*1_000 + c
}

type center struct {
	device  string
	client  *http.Client
	mu      sync.Mutex
	latest  string // newest release the center has, "" until known
	minimum int    // releases below this must update
}

// newCenter loads (or makes) this copy's random id, kept in the data folder
func newCenter(data string) *center {
	c := &center{client: &http.Client{Timeout: 15 * time.Second}}
	file := filepath.Join(data, "device")
	if b, err := os.ReadFile(file); err == nil && len(bytes.TrimSpace(b)) == 32 {
		c.device = string(bytes.TrimSpace(b))
	} else {
		b := make([]byte, 16)
		rand.Read(b)
		c.device = hex.EncodeToString(b)
		_ = os.WriteFile(file, []byte(c.device+"\n"), 0o600)
	}
	return c
}

func (c *center) on() bool { return buildOf(version) > 0 }

// status is what the page shows: this version, and a newer one if there is
func (c *center) status() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := map[string]any{"version": version}
	if c.on() && buildOf(c.latest) > buildOf(version) {
		s["update"] = c.latest
		s["required"] = buildOf(version) < c.minimum
	}
	return s
}

// run says hello at start, then every few minutes as the center asks, asks for the newest release every 6 hours,
// and says goodbye when ctx ends
func (c *center) run(ctx context.Context) {
	if !c.on() {
		return
	}
	beat := 10 * time.Minute
	if every, err := c.hello(ctx, "start"); err == nil && every > 0 {
		beat = every
	}
	c.check(ctx)
	tick, look := time.NewTicker(beat), time.NewTicker(6*time.Hour)
	defer tick.Stop()
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			bye, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			c.hello(bye, "stop")
			cancel()
			return
		case <-tick.C:
			c.hello(ctx, "beat")
		case <-look.C:
			c.check(ctx)
		}
	}
}

func (c *center) hello(ctx context.Context, event string) (time.Duration, error) {
	body, _ := json.Marshal(map[string]any{
		"device": c.device, "event": event, "version": version, "build": buildOf(version),
		"platform": centerPlat, "channel": "stable", "timezone": time.Local.String(),
		"os": runtime.GOOS + "/" + runtime.GOARCH, "model": "yesnas",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, centerURL+"/v1/"+centerApp+"/hello", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	var out struct {
		Every int `json:"every"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&out) != nil {
		return 0, fmt.Errorf("hello: %s", res.Status)
	}
	return time.Duration(out.Every) * time.Second, nil
}

// check asks for the newest release and keeps it only if the center's signature is good
func (c *center) check(ctx context.Context) {
	url := fmt.Sprintf("%s/v1/%s/stable?platform=%s&build=%d&version=%s&device=%s", centerURL, centerApp, centerPlat, buildOf(version), version, c.device)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return
	}
	res, err := c.client.Do(req)
	if err != nil {
		slog.Info("release center unreachable", "err", err)
		return
	}
	defer res.Body.Close()
	var got struct {
		Manifest  string `json:"manifest"`
		Signature string `json:"signature"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&got) != nil {
		return
	}
	m, ok := verify(got.Manifest, got.Signature)
	if !ok {
		slog.Warn("release center answer has a bad signature")
		return
	}
	c.mu.Lock()
	c.latest, c.minimum = m.Version, m.MinBuild
	c.mu.Unlock()
}

type manifest struct {
	App      string `json:"app"`
	Version  string `json:"version"`
	Build    int    `json:"build"`
	MinBuild int    `json:"minBuild"`
}

func verify(text, signature string) (manifest, bool) {
	var m manifest
	key, _ := base64.StdEncoding.DecodeString(centerKey)
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, []byte(text), sig) {
		return m, false
	}
	if json.Unmarshal([]byte(text), &m) != nil || m.App != centerApp || m.Build != buildOf(m.Version) {
		return m, false
	}
	return m, true
}
