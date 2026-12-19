package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// User is who signed in through YesNAS
type User struct {
	Sub   string `json:"-"`
	Name  string `json:"name"`
	Admin bool   `json:"admin"`
}

type session struct {
	User
	expires time.Time
}

type pending struct {
	verifier, back string
	at             time.Time
}

// Auth signs people in with YesNAS's single sign-on and keeps their sessions in memory: a restart only means signing in again, which needs no clicks
type Auth struct {
	cfg      Config
	mu       sync.Mutex
	sessions map[string]session
	states   map[string]pending
	client   *http.Client
}

const cookieName = "dl_session"
const sessionLife = 12 * time.Hour

func newAuth(cfg Config) *Auth {
	return &Auth{cfg: cfg, sessions: map[string]session{}, states: map[string]pending{}, client: &http.Client{Timeout: 15 * time.Second}}
}

func randomText(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// prefix is where YesNAS put this app, /apps/<id>
func prefix(r *http.Request) string {
	if p := r.Header.Get("X-Forwarded-Prefix"); strings.HasPrefix(p, "/") {
		return strings.TrimSuffix(p, "/")
	}
	return ""
}

// callback is the address YesNAS sends people back to; it must be in the client's list in YesNAS
func callback(r *http.Request) string {
	scheme := r.Header.Get("X-Forwarded-Proto")
	if scheme != "https" {
		scheme = "http"
	}
	return scheme + "://" + r.Host + prefix(r) + "/auth/callback"
}

// user returns the signed-in user; it is nil when there is none, or when a different person is now signed in to YesNAS
func (a *Auth) user(r *http.Request) *User {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[c.Value]
	if !ok || time.Now().After(s.expires) {
		delete(a.sessions, c.Value)
		return nil
	}
	if host := r.Header.Get("X-Host-User"); host != "" && host != s.Sub {
		delete(a.sessions, c.Value)
		return nil
	}
	return &s.User
}

// login starts single sign-on; back is the page to return to
func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	state, verifier := randomText(24), randomText(48)
	back := r.URL.Query().Get("back")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") {
		back = "/"
	}
	a.mu.Lock()
	for k, p := range a.states {
		if time.Since(p.at) > 10*time.Minute {
			delete(a.states, k)
		}
	}
	a.states[state] = pending{verifier, back, time.Now()}
	a.mu.Unlock()
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id": {a.cfg.Client}, "redirect_uri": {callback(r)}, "response_type": {"code"}, "scope": {"openid profile"},
		"state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}
	http.Redirect(w, r, "/oidc/authorize?"+q.Encode(), http.StatusFound)
}

// finish takes the code YesNAS sent back, asks YesNAS who it is, and starts a session
func (a *Auth) finish(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a.mu.Lock()
	p, ok := a.states[q.Get("state")]
	delete(a.states, q.Get("state"))
	a.mu.Unlock()
	if !ok || q.Get("code") == "" {
		http.Error(w, "Sign-in expired. Open the page again.", http.StatusBadRequest)
		return
	}
	u, err := a.exchange(r.Context(), q.Get("code"), p.verifier, callback(r))
	if err != nil {
		http.Error(w, "Sign-in failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	id := randomText(32)
	a.mu.Lock()
	a.sessions[id] = session{*u, time.Now().Add(sessionLife)}
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id, Path: prefix(r) + "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: int(sessionLife.Seconds())})
	http.Redirect(w, r, prefix(r)+p.back, http.StatusFound)
}

func (a *Auth) exchange(ctx context.Context, code, verifier, redirect string) (*User, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}, "client_id": {a.cfg.Client}, "client_secret": {a.cfg.Secret}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.Host+"/oidc/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var tok struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error_description"`
	}
	if err := a.do(req, &tok); err != nil {
		return nil, err
	}
	if tok.AccessToken == "" {
		return nil, errors.New(tok.Error)
	}
	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, a.cfg.Host+"/oidc/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	var info struct {
		Sub  string `json:"sub"`
		Name string `json:"preferred_username"`
		Role string `json:"role"`
	}
	if err := a.do(req, &info); err != nil {
		return nil, err
	}
	if info.Sub == "" || info.Name == "" {
		return nil, errors.New("YesNAS didn't say who is signed in")
	}
	return &User{Sub: info.Sub, Name: info.Name, Admin: info.Role == "admin"}, nil
}

func (a *Auth) do(req *http.Request, v any) error {
	res, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 && res.StatusCode != http.StatusBadRequest {
		return fmt.Errorf("YesNAS replied %s", res.Status)
	}
	return json.NewDecoder(res.Body).Decode(v)
}

// Access is YesNAS's answer about a folder
type Access struct {
	Read  bool     `json:"read"`
	Write bool     `json:"write"`
	Path  string   `json:"path"`
	Skip  []string `json:"skip"`
}

// Home is the user's photos folder in their personal files and who owns files there
type Home struct {
	Path string `json:"path"`
	UID  int    `json:"uid"`
	GID  int    `json:"gid"`
}

// errNoFolder means YesNAS said the folder doesn't exist or can't be used
var errNoFolder = errors.New("folder not found")

// ask calls YesNAS for a user with the app's import token; it only answers on this machine
func (a *Auth) ask(ctx context.Context, user, path string, in, out any) error {
	body, _ := json.Marshal(in)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.Host+"/api/v1/webapps/"+a.cfg.AppID+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Import-Token", a.cfg.Token)
	req.Header.Set("X-On-Behalf-Of", user)
	res, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusBadRequest:
		return errNoFolder
	case res.StatusCode >= 300:
		return fmt.Errorf("YesNAS replied %s", res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func (a *Auth) access(ctx context.Context, user, path string) (Access, error) {
	var out Access
	return out, a.ask(ctx, user, "/sources/check", map[string]string{"path": path}, &out)
}

func (a *Auth) home(ctx context.Context, user string) (Home, error) {
	var out Home
	return out, a.ask(ctx, user, "/home", struct{}{}, &out)
}
