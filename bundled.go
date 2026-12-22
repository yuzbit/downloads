package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Bundled site managers: when YesNAS installs this app it can install Prowlarr and Jackett beside it. Each one's
// config folder is mounted here read-only, so this app reads its API key, gives it a sign-in (the user name and
// password YesNAS made), and adds it as a search source, once: a source an admin later removes stays removed.

// bundled is one manager installed beside this app
type bundled struct {
	Kind string // "prowlarr" or "jackett"
	Name string
	URL  string // where this app reaches it
	Dir  string // its config folder, in this container
}

// bundledFrom reads them from the environment: DL_PROWLARR_URL and DL_PROWLARR_DIR, DL_JACKETT_URL and DL_JACKETT_DIR
func bundledFrom() []bundled {
	var out []bundled
	for _, b := range []bundled{{Kind: "prowlarr", Name: "Prowlarr"}, {Kind: "jackett", Name: "Jackett"}} {
		up := strings.ToUpper(b.Kind)
		b.URL, b.Dir = os.Getenv("DL_"+up+"_URL"), os.Getenv("DL_"+up+"_DIR")
		if b.URL != "" && b.Dir != "" {
			out = append(out, b)
		}
	}
	return out
}

// apiKey reads the manager's API key from its config file; empty until it has written one
func (b bundled) apiKey() string {
	switch b.Kind {
	case "prowlarr":
		raw, err := os.ReadFile(filepath.Join(b.Dir, "config.xml"))
		if err != nil {
			return ""
		}
		var c struct {
			APIKey string `xml:"ApiKey"`
		}
		_ = xml.Unmarshal(raw, &c)
		return c.APIKey
	case "jackett":
		raw, err := os.ReadFile(filepath.Join(b.Dir, "Jackett", "ServerConfig.json"))
		if err != nil {
			return ""
		}
		var c struct {
			APIKey string `json:"APIKey"`
		}
		_ = json.Unmarshal(raw, &c)
		return c.APIKey
	}
	return ""
}

// linkBundled adds each bundled manager that hasn't been added yet, trying again while it starts up
func (a *App) linkBundled(ctx context.Context) {
	user, pass := env("DL_MANAGER_USER", "admin"), os.Getenv("DL_MANAGER_PASSWORD")
	var wg sync.WaitGroup
	defer func() {
		go func() {
			wg.Wait()
			a.pickSites(ctx)
		}()
	}()
	for _, b := range bundledFrom() {
		wg.Go(func() {
			wait := 5 * time.Second
			for {
				a.store.mu.Lock()
				done := a.store.Bundled[b.Kind]
				a.store.mu.Unlock()
				if done {
					return
				}
				err := a.linkOne(ctx, b, user, pass)
				if err == nil {
					slog.Info("added bundled search source", "kind", b.Kind)
					return
				}
				slog.Debug("bundled search source not ready", "kind", b.Kind, "err", err)
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
				wait = min(wait*2, 2*time.Minute)
			}
		})
	}
}

func (a *App) linkOne(ctx context.Context, b bundled, user, pass string) error {
	key := b.apiKey()
	if key == "" {
		return errors.New("no API key yet")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	src := Source{Name: b.Name, URL: b.URL, APIKey: key}
	if pass != "" {
		var err error
		switch b.Kind {
		case "prowlarr":
			err = prowlarrLogin(ctx, src, user, pass)
		case "jackett":
			err = jackettLogin(ctx, b.URL, pass)
		}
		if err != nil {
			return err
		}
		src.User, src.Password = user, pass
		if b.Kind == "jackett" {
			src.User = "" // Jackett asks for a password only
		}
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	if a.store.Bundled == nil {
		a.store.Bundled = map[string]bool{}
	}
	same := func(s Source) bool { return strings.TrimRight(s.URL, "/") == strings.TrimRight(b.URL, "/") }
	found := false
	for i, s := range a.store.Sources {
		if same(s) { // added by hand before: give it the key and sign-in
			a.store.Sources[i].APIKey, a.store.Sources[i].User, a.store.Sources[i].Password = key, src.User, src.Password
			found = true
		}
	}
	if !found {
		src.ID = randomText(6)
		a.store.Sources = append(a.store.Sources, src)
	}
	a.store.Bundled[b.Kind] = true
	return a.store.write()
}

// prowlarrLogin turns on Prowlarr's sign-in page with this user name and password
func prowlarrLogin(ctx context.Context, src Source, user, pass string) error {
	var host map[string]any
	if err := prowlarrCall(ctx, src, http.MethodGet, "api/v1/config/host", nil, &host); err != nil {
		return err
	}
	id, _ := host["id"].(float64)
	if host["authenticationMethod"] == "forms" && host["username"] == user {
		return nil
	}
	host["authenticationMethod"] = "forms"
	host["authenticationRequired"] = "enabled"
	host["username"], host["password"], host["passwordConfirmation"] = user, pass, pass
	return prowlarrCall(ctx, src, http.MethodPut, fmt.Sprintf("api/v1/config/host/%d", int(id)), host, nil)
}

// jackettLogin gives Jackett an admin password while it has none; one it already has is left as it is
func jackettLogin(ctx context.Context, base, pass string) error {
	j, err := newJackett(ctx, Source{URL: base})
	if errors.Is(err, errJackettPassword) {
		return nil
	}
	if err != nil {
		return err
	}
	b, _ := json.Marshal(pass)
	return j.call(ctx, http.MethodPost, "api/v2.0/server/adminpassword", b, nil)
}

// jackettSignIn sends the admin password to Jackett's sign-in form; false when Jackett still asks for it
func jackettSignIn(ctx context.Context, c *http.Client, base *url.URL, pass string) (bool, error) {
	form := url.Values{"password": {pass}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base.JoinPath("UI/Dashboard").String(), bytes.NewReader([]byte(form)))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.Do(req)
	if err != nil {
		return false, bare(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return !strings.HasSuffix(strings.ToLower(res.Request.URL.Path), "/ui/login"), nil
}
