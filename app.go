package main

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type App struct {
	cfg    Config
	aria   *Aria
	auth   *Auth
	store  *Store
	checks checking
	ports  ports
	center *center // the release center: newest version
}

func newApp(cfg Config, aria *Aria) (*App, error) {
	st, err := openStore(cfg.Data)
	if err != nil {
		return nil, err
	}
	return &App{cfg: cfg, aria: aria, auth: newAuth(cfg), store: st}, nil
}

func (a *App) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/login", a.auth.login)
	mux.HandleFunc("GET /auth/callback", a.auth.finish)
	api := func(pattern string, h func(http.ResponseWriter, *http.Request, *User)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			u := a.auth.user(r)
			if u == nil {
				fail(w, http.StatusUnauthorized, "Sign in again")
				return
			}
			h(w, r, u)
		})
	}
	// YesNAS lists everyone's downloads with its background tasks; it proves itself with the token it gave this app
	mux.HandleFunc("GET /api/progress", a.progress)
	api("GET /api/me", a.me)
	api("GET /api/tasks", a.tasks)
	api("POST /api/tasks", a.add)
	api("POST /api/torrent", a.addTorrent)
	api("POST /api/tasks/{gid}/{do}", a.act)
	api("DELETE /api/tasks/{gid}", a.remove)
	api("POST /api/all/{do}", a.actAll)
	api("DELETE /api/done", a.clearDone)
	api("GET /api/folders", a.folders)
	api("GET /api/places", a.places)
	api("DELETE /api/places", a.dropPlace)
	api("GET /api/search", a.search)
	api("GET /api/sources", a.sources)
	api("PUT /api/sources", a.saveSources)
	api("POST /api/sources/test", a.testSource)
	api("GET /api/port", a.portInfo)
	api("POST /api/port/check", a.checkPort)
	api("GET /api/sites", a.sites)
	api("POST /api/sites/check", a.checkSites)
	api("PUT /api/sites", a.saveSites)
	api("GET /api/filter", a.getFilter)
	api("PUT /api/filter", a.saveFilter)
	api("GET /api/speed", a.speed)
	api("PUT /api/speed", a.saveSpeed)
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (a *App) me(w http.ResponseWriter, r *http.Request, u *User) {
	dir, _ := a.defaultDir(r.Context(), u, r.URL.Query().Get("lang"))
	a.store.mu.Lock()
	chosen := a.store.Dirs[u.Name] != ""
	a.store.mu.Unlock()
	if dir != "" && !chosen {
		// the default folder is there in Files from the first visit, not only after the first download
		if _, err := a.writable(r.Context(), u, dir); err != nil {
			slog.Debug("default folder", "err", err)
		}
	}
	me := map[string]any{"name": u.Name, "admin": u.Admin, "dir": dir, "sources": len(a.store.Sources) > 0}
	if a.center != nil {
		for k, v := range a.center.status() {
			me[k] = v
		}
	}
	reply(w, me)
}

// defaultDir is the folder a user last saved to, or Downloads next to their photos folder. A folder named in either
// language that is there already is used; a new one is named in English, like the photos folder YesNAS makes, so
// changing the language doesn't make a second one.
func (a *App) defaultDir(ctx context.Context, u *User, lang string) (string, error) {
	a.store.mu.Lock()
	d := a.store.Dirs[u.Name]
	a.store.mu.Unlock()
	if d != "" {
		return d, nil
	}
	h, err := a.auth.home(ctx, u.Name)
	if err != nil {
		return "", err
	}
	home := path.Dir(h.Path)
	names := []string{"Downloads", "下载"}
	if lang == "zh" {
		names = []string{"下载", "Downloads"}
	}
	for _, n := range names {
		if in, ok := a.cfg.inside(path.Join(home, n)); ok {
			if st, err := os.Stat(in); err == nil && st.IsDir() {
				return path.Join(home, n), nil
			}
		}
	}
	return path.Join(home, "Downloads"), nil
}

// Task is one download as the page shows it
type Task struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // url bt
	State   string `json:"state"`
	Total   int64  `json:"total"`
	Done    int64  `json:"done"`
	Down    int64  `json:"down"`
	Up      int64  `json:"up"`
	Peers   int    `json:"peers"`
	Seeds   int    `json:"seeds"`
	Dir     string `json:"dir"`
	Path    string `json:"path,omitempty"` // what it made: its one file, or the folder holding its files
	Error   string `json:"error,omitempty"`
	Owner   string `json:"owner"`
	Added   int64  `json:"added"`
	Ended   int64  `json:"ended,omitempty"`
	At      int64  `json:"at,omitempty"`      // when a scheduled download starts
	Planned bool   `json:"planned,omitempty"` // it was scheduled
}

func num(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }

func (a *App) view(s Status, m *Meta) Task {
	t := Task{ID: s.GID, Total: num(s.TotalLength), Done: num(s.CompletedLength), Down: num(s.DownloadSpeed), Up: num(s.UploadSpeed), Peers: int(num(s.Connections)), Seeds: int(num(s.NumSeeders)), Dir: a.cfg.outside(s.Dir), Kind: "url"}
	if s.InfoHash != "" || s.Bittorrent != nil {
		t.Kind = "bt"
	}
	switch {
	case s.Bittorrent != nil && s.Bittorrent.Info != nil && s.Bittorrent.Info.Name != "":
		t.Name = s.Bittorrent.Info.Name
	case len(s.Files) > 0 && s.Files[0].Path != "":
		t.Name = filepath.Base(s.Files[0].Path)
	case len(s.Files) > 0 && len(s.Files[0].URIs) > 0:
		u := s.Files[0].URIs[0].URI
		if strings.HasPrefix(u, "magnet:") {
			t.Name = magnetName(u)
		} else {
			t.Name = path.Base(strings.SplitN(u, "?", 2)[0])
		}
	}
	t.State = map[string]string{"active": "run", "waiting": "wait", "paused": "paused", "error": "fail", "complete": "done", "removed": "fail"}[s.Status]
	if s.Status == "active" && s.Seeder == "true" {
		t.State = "seed"
	}
	if s.Status == "active" && t.Kind == "bt" && t.Total == 0 {
		t.State = "meta" // a magnet still finding the torrent's details
	}
	if s.Status == "error" || s.Status == "removed" {
		t.Error = s.ErrorMessage
	}
	if m != nil {
		t.Owner, t.Added, t.Ended, t.Planned = m.Owner, m.Added, m.Done, m.Planned
		if m.At > 0 && (s.Status == "paused" || s.Status == "waiting") {
			t.State, t.At = "sched", m.At
		}
		if m.Held && s.Status == "paused" {
			t.State = "held" // waits for the download hours
		}
	}
	if p := made(s); p != "" {
		t.Path = a.cfg.outside(p)
	}
	return t
}

// made is what a download put in its folder: its one file, or the top folder holding its files
func made(s Status) string {
	dir := path.Clean(s.Dir)
	top := ""
	for _, f := range s.Files {
		p := path.Clean(f.Path)
		if f.Path == "" || !strings.HasPrefix(p, dir+"/") {
			continue
		}
		first, _, _ := strings.Cut(strings.TrimPrefix(p, dir+"/"), "/")
		if top != "" && top != first {
			return "" // spread over several items: nothing single to open
		}
		top = first
	}
	if top == "" {
		return ""
	}
	return path.Join(dir, top)
}

func magnetName(u string) string {
	if i := strings.Index(u, "dn="); i >= 0 {
		v := u[i+3:]
		if j := strings.IndexByte(v, '&'); j >= 0 {
			v = v[:j]
		}
		if s, err := urlUnescape(v); err == nil && s != "" {
			return s
		}
	}
	return "magnet"
}

// list returns the downloads a user may see: their own, or everyone's for an admin.
// A magnet's metadata download is hidden once it was followed by the real one, which takes over its owner.
func (a *App) list(ctx context.Context, u *User) ([]Task, error) {
	all, err := a.aria.all(ctx)
	if err != nil {
		return nil, err
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	out := []Task{}
	seen := map[string]bool{}
	for _, s := range all {
		seen[s.GID] = true
	}
	for gid, m := range a.store.Tasks {
		if !seen[gid] && m.Last != nil && (m.Owner == u.Name || u.Admin) {
			t := a.view(m.Last.status(gid), m)
			t.Name = m.Last.Name
			out = append(out, t)
		}
	}
	for _, s := range all {
		if len(s.FollowedBy) > 0 {
			continue
		}
		m := a.store.Tasks[s.GID]
		if m == nil && s.Following != "" {
			m = a.store.Tasks[s.Following]
		}
		if m == nil || (m.Owner != u.Name && !u.Admin) {
			continue
		}
		out = append(out, a.view(s, m))
	}
	slices.SortStableFunc(out, func(x, y Task) int { return int(y.Added - x.Added) })
	return out, nil
}

func (a *App) tasks(w http.ResponseWriter, r *http.Request, u *User) {
	list, err := a.list(r.Context(), u)
	if err != nil {
		fail(w, http.StatusBadGateway, "The download engine isn't responding")
		return
	}
	var down, up int64
	for _, t := range list {
		down, up = down+t.Down, up+t.Up
	}
	reply(w, map[string]any{"tasks": list, "down": down, "up": up})
}

// progress is every user's downloads, for YesNAS's background tasks. Only YesNAS may ask: it sends the token it gave this app.
func (a *App) progress(w http.ResponseWriter, r *http.Request) {
	got := r.Header.Get("X-Import-Token")
	if a.cfg.Token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(a.cfg.Token)) != 1 {
		fail(w, http.StatusUnauthorized, "Not allowed")
		return
	}
	list, err := a.list(r.Context(), &User{Admin: true})
	if err != nil {
		fail(w, http.StatusBadGateway, "The download engine isn't responding")
		return
	}
	reply(w, map[string]any{"tasks": list})
}

// writable checks with YesNAS that the user may write in dir, creating it inside a folder they may write in, and returns the place in the container
func (a *App) writable(ctx context.Context, u *User, dir string) (string, error) {
	dir = path.Clean("/" + strings.TrimSpace(dir))
	in, ok := a.cfg.inside(dir)
	if !ok {
		return "", errors.New("Choose a folder in your storage")
	}
	check := dir
	if _, err := os.Stat(in); errors.Is(err, fs.ErrNotExist) {
		check = path.Dir(dir) // a new folder: the one above must be writable
	}
	acc, err := a.auth.access(ctx, u.Name, check)
	if errors.Is(err, errNoFolder) {
		return "", errors.New("That folder doesn't exist")
	}
	if err != nil {
		return "", errors.New("Can't check the folder right now")
	}
	if !acc.Write {
		return "", errors.New("You can't save to that folder")
	}
	if check != dir {
		if err := os.Mkdir(in, 0o775); err != nil && !errors.Is(err, fs.ErrExist) {
			return "", errors.New("Can't create that folder")
		}
		if uid, gid, ok := owner(path.Dir(in)); ok {
			_ = os.Chown(in, uid, gid) // like the folder it is in
		}
	}
	return in, nil
}

// remember keeps a new download's owner and the folder as the user's next default
func (a *App) remember(ctx context.Context, u *User, gid, dir string, at int64) {
	h, _ := a.auth.home(ctx, u.Name)
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	a.store.Tasks[gid] = &Meta{Owner: u.Name, UID: h.UID, GID: h.GID, Added: time.Now().Unix(), At: at, Planned: at > 0}
	a.store.Dirs[u.Name] = dir
	if !slices.Contains(a.store.Places[u.Name], dir) {
		a.store.Places[u.Name] = append(a.store.Places[u.Name], dir)
	}
	if err := a.store.write(); err != nil {
		slog.Error("saving", "err", err)
	}
}

// later is at when it is still to come, and 0 (start now) when it isn't
func later(at int64) int64 {
	if at > time.Now().Unix() {
		return at
	}
	return 0
}

// startOpts are aria2's options for a new download into dir: one to start later is added paused
func startOpts(dir string, at int64) map[string]string {
	o := map[string]string{"dir": dir}
	if later(at) > 0 {
		o["pause"] = "true"
	}
	return o
}

func okLink(s string) bool {
	for _, p := range []string{"http://", "https://", "ftp://", "sftp://", "magnet:?"} {
		if strings.HasPrefix(strings.ToLower(s), p) {
			return true
		}
	}
	return false
}

func (a *App) add(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Links []string `json:"links"`
		Dir   string   `json:"dir"`
		At    int64    `json:"at"` // start then instead of now
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	var links []string
	for _, l := range in.Links {
		if l = strings.TrimSpace(l); l != "" {
			if !okLink(l) {
				fail(w, http.StatusBadRequest, "Links must start with http, https, ftp or magnet")
				return
			}
			links = append(links, l)
		}
	}
	if len(links) == 0 {
		fail(w, http.StatusBadRequest, "Enter at least one link")
		return
	}
	dir, err := a.writable(r.Context(), u, in.Dir)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	opts := startOpts(dir, in.At)
	added, why := 0, "The download engine didn't take the links"
	for _, l := range links {
		var gid string
		magnet, torrent, ours, err := a.fromSource(r.Context(), l)
		switch {
		case ours && err != nil:
			slog.Warn("search source link", "err", err)
			why = "The search source didn't give a torrent"
			continue
		case torrent != nil:
			err = a.aria.into(r.Context(), &gid, "aria2.addTorrent", base64.StdEncoding.EncodeToString(torrent), []string{}, opts)
		default:
			if magnet != "" {
				l = magnet
			}
			err = a.aria.into(r.Context(), &gid, "aria2.addUri", []string{l}, opts)
		}
		if err != nil {
			slog.Warn("adding", "err", err)
			continue
		}
		a.remember(r.Context(), u, gid, a.cfg.outside(dir), later(in.At))
		added++
	}
	if added == 0 {
		fail(w, http.StatusBadGateway, why)
		return
	}
	reply(w, map[string]int{"added": added})
}

func (a *App) addTorrent(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Data string `json:"data"` // base64 of the .torrent file
		Dir  string `json:"dir"`
		At   int64  `json:"at"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12<<20)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	if _, err := base64.StdEncoding.DecodeString(in.Data); err != nil || in.Data == "" {
		fail(w, http.StatusBadRequest, "That isn't a torrent file")
		return
	}
	dir, err := a.writable(r.Context(), u, in.Dir)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	var gid string
	if err := a.aria.into(r.Context(), &gid, "aria2.addTorrent", in.Data, []string{}, startOpts(dir, in.At)); err != nil {
		slog.Warn("add torrent", "err", err)
		if strings.Contains(err.Error(), "already registered") {
			fail(w, http.StatusConflict, "This torrent is already downloading")
		} else if strings.Contains(err.Error(), "Bencode") {
			// not a torrent inside, often a .torrent that is itself still being downloaded (all zeros so far)
			fail(w, http.StatusBadRequest, "This isn't a valid torrent file. It may not have finished downloading")
		} else {
			fail(w, http.StatusBadRequest, "Couldn't add the torrent")
		}
		return
	}
	a.remember(r.Context(), u, gid, a.cfg.outside(dir), later(in.At))
	reply(w, map[string]int{"added": 1})
}

// mine finds a download the user may change
func (a *App) mine(u *User, gid string) bool {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	m := a.store.Tasks[gid]
	return m != nil && (m.Owner == u.Name || u.Admin)
}

// owned finds the record of a download, also through the magnet it came from
func (a *App) owned(ctx context.Context, u *User, gid string) (Status, bool) {
	var s Status
	if err := a.aria.into(ctx, &s, "aria2.tellStatus", gid, statusKeys); err != nil {
		a.store.mu.Lock()
		m := a.store.Tasks[gid]
		a.store.mu.Unlock()
		if m == nil || m.Last == nil {
			return s, false
		}
		return m.Last.status(gid), a.mine(u, gid)
	}
	if a.mine(u, gid) || (s.Following != "" && a.mine(u, s.Following)) {
		return s, true
	}
	return s, false
}

func (a *App) act(w http.ResponseWriter, r *http.Request, u *User) {
	gid := r.PathValue("gid")
	s, ok := a.owned(r.Context(), u, gid)
	if !ok {
		fail(w, http.StatusNotFound, "Download not found")
		return
	}
	var err error
	switch r.PathValue("do") {
	case "pause": // paused by hand, it no longer starts by itself when the download hours come. Forced: a torrent doesn't wait to tell its trackers
		a.hold(gid, false)
		_, err = a.aria.call(r.Context(), "aria2.forcePause", gid)
	case "resume", "start": // starting a scheduled download now forgets its time
		a.plan(gid, 0)
		a.hold(gid, false)
		_, err = a.aria.call(r.Context(), "aria2.unpause", gid)
	case "schedule":
		var in struct {
			At int64 `json:"at"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in) != nil || later(in.At) == 0 {
			fail(w, http.StatusBadRequest, "Choose a time that is still to come")
			return
		}
		if s.Status == "active" || s.Status == "waiting" {
			_, err = a.aria.call(r.Context(), "aria2.forcePause", gid)
		}
		if err == nil {
			a.plan(gid, in.At)
		}
	case "retry":
		err = a.retry(r.Context(), u, s)
	default:
		fail(w, http.StatusNotFound, "Unknown action")
		return
	}
	if err != nil {
		fail(w, http.StatusBadGateway, "The download engine didn't do it")
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// hold marks a download as paused for the download hours, or not
func (a *App) hold(gid string, on bool) {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	if m := a.store.Tasks[gid]; m != nil && m.Held != on {
		m.Held = on
		if err := a.store.write(); err != nil {
			slog.Error("saving", "err", err)
		}
	}
}

// plan sets when a download starts; 0 is no time
func (a *App) plan(gid string, at int64) {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	m := a.store.Tasks[gid]
	if m == nil {
		return
	}
	m.At = at
	if at > 0 {
		m.Planned = true
	}
	if err := a.store.write(); err != nil {
		slog.Error("saving", "err", err)
	}
}

// retry adds a failed download again from its links into the same folder
func (a *App) retry(ctx context.Context, u *User, s Status) error {
	var uris []string
	for _, f := range s.Files {
		for _, x := range f.URIs {
			if !slices.Contains(uris, x.URI) {
				uris = append(uris, x.URI)
			}
		}
	}
	if len(uris) == 0 {
		return errors.New("no links")
	}
	var gid string
	if err := a.aria.into(ctx, &gid, "aria2.addUri", uris[:1], map[string]string{"dir": s.Dir}); err != nil {
		return err
	}
	a.store.mu.Lock()
	old := a.store.Tasks[s.GID]
	if old != nil {
		a.store.Tasks[gid] = &Meta{Owner: old.Owner, UID: old.UID, GID: old.GID, Added: time.Now().Unix()}
		delete(a.store.Tasks, s.GID)
		_ = a.store.write()
	}
	a.store.mu.Unlock()
	_, _ = a.aria.call(ctx, "aria2.removeDownloadResult", s.GID)
	return nil
}

func (a *App) remove(w http.ResponseWriter, r *http.Request, u *User) {
	gid := r.PathValue("gid")
	s, ok := a.owned(r.Context(), u, gid)
	if !ok {
		fail(w, http.StatusNotFound, "Download not found")
		return
	}
	a.drop(r.Context(), s, r.URL.Query().Get("files") == "1")
	reply(w, map[string]bool{"ok": true})
}

// drop stops a download, forgets it, and deletes its files when asked. Only files inside the storage mounts are deleted.
func (a *App) drop(ctx context.Context, s Status, files bool) {
	if s.Status == "active" || s.Status == "waiting" || s.Status == "paused" {
		_, _ = a.aria.call(ctx, "aria2.forceRemove", s.GID)
		for range 20 { // wait until it has let go of its files
			var now Status
			if a.aria.into(ctx, &now, "aria2.tellStatus", s.GID, []string{"status"}) != nil || now.Status == "removed" {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	_, _ = a.aria.call(ctx, "aria2.removeDownloadResult", s.GID)
	if files {
		a.deleteFiles(s)
	}
	a.store.mu.Lock()
	delete(a.store.Tasks, s.GID)
	_ = a.store.write()
	a.store.mu.Unlock()
}

func (a *App) deleteFiles(s Status) {
	dir := path.Clean(s.Dir)
	if _, ok := a.cfg.inside(a.cfg.outside(dir)); !ok {
		return
	}
	dropMetadata(s)
	var top []string // for a torrent, the folder it made
	for _, f := range s.Files {
		p := path.Clean(f.Path)
		if f.Path == "" || !strings.HasPrefix(p, dir+"/") {
			continue
		}
		_ = os.Remove(p)
		_ = os.Remove(p + ".aria2")
		rel := strings.SplitN(strings.TrimPrefix(p, dir+"/"), "/", 2)
		if len(rel) == 2 && !slices.Contains(top, rel[0]) {
			top = append(top, rel[0])
		}
	}
	for _, t := range top { // remove the torrent's folders once empty, deepest first
		root := path.Join(dir, t)
		var dirs []string
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				dirs = append(dirs, p)
			}
			return nil
		})
		for i := len(dirs) - 1; i >= 0; i-- {
			_ = os.Remove(dirs[i])
		}
	}
}

func (a *App) actAll(w http.ResponseWriter, r *http.Request, u *User) {
	list, err := a.list(r.Context(), u)
	if err != nil {
		fail(w, http.StatusBadGateway, "The download engine isn't responding")
		return
	}
	do := r.PathValue("do")
	for _, t := range list {
		switch {
		case do == "pause" && (t.State == "run" || t.State == "wait" || t.State == "meta"):
			_, _ = a.aria.call(r.Context(), "aria2.forcePause", t.ID)
		case do == "resume" && t.State == "paused":
			_, _ = a.aria.call(r.Context(), "aria2.unpause", t.ID)
		}
	}
	reply(w, map[string]bool{"ok": true})
}

// clearDone forgets the user's finished and failed downloads; files stay
func (a *App) clearDone(w http.ResponseWriter, r *http.Request, u *User) {
	list, err := a.list(r.Context(), u)
	if err != nil {
		fail(w, http.StatusBadGateway, "The download engine isn't responding")
		return
	}
	for _, t := range list {
		if t.State == "done" || t.State == "fail" {
			a.drop(r.Context(), Status{GID: t.ID, Status: "complete"}, false)
		}
	}
	reply(w, map[string]bool{"ok": true})
}

// folders lists the folders inside one the user may read, for choosing where to save
func (a *App) folders(w http.ResponseWriter, r *http.Request, u *User) {
	p := path.Clean("/" + r.URL.Query().Get("path"))
	in, ok := a.cfg.inside(p)
	if !ok {
		fail(w, http.StatusBadRequest, "Choose a folder in your storage")
		return
	}
	acc, err := a.auth.access(r.Context(), u.Name, p)
	if err != nil || !acc.Read {
		fail(w, http.StatusForbidden, "You can't open that folder")
		return
	}
	entries, err := os.ReadDir(in)
	if err != nil {
		fail(w, http.StatusNotFound, "That folder doesn't exist")
		return
	}
	names := []string{}
	for _, e := range entries {
		full := path.Join(p, e.Name())
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !slices.Contains(acc.Skip, full) {
			names = append(names, e.Name())
		}
	}
	reply(w, map[string]any{"path": p, "write": acc.Write, "folders": names})
}

// watch gives finished files to their owner, and notes when downloads finished
func (a *App) watch(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		all, err := a.aria.all(ctx)
		if err != nil {
			continue
		}
		a.store.mu.Lock()
		changed := false
		for _, s := range all {
			m := a.store.Tasks[s.GID]
			if m == nil && s.Following != "" { // the real download behind a magnet takes over its record
				if p := a.store.Tasks[s.Following]; p != nil {
					m = &Meta{Owner: p.Owner, UID: p.UID, GID: p.GID, Added: p.Added, Planned: p.Planned}
					a.store.Tasks[s.GID] = m
					changed = true
				}
			}
			if m == nil {
				continue
			}
			if m.At > 0 && time.Now().Unix() >= m.At {
				if s.Status == "paused" {
					_, _ = a.aria.call(ctx, "aria2.unpause", s.GID)
				}
				m.At, changed = 0, true
			}
			finished := s.Status == "complete" || (s.Status == "active" && s.Seeder == "true")
			if finished && len(s.FollowedBy) == 0 && !m.Given {
				give(s)
				dropMetadata(s) // only needed to carry on after a restart, and a finished download doesn't
				m.Given, changed = true, true
			}
			if finished && m.Done == 0 {
				m.Done, changed = time.Now().Unix(), true
			}
			// aria2 forgets a download that is seeding when it restarts; keep it as done, so it stays in the list
			if finished && len(s.FollowedBy) == 0 && m.Last == nil {
				m.Last, changed = a.snapshot(s), true
				m.Last.Status = "complete"
			}
			if (s.Status == "complete" || s.Status == "error") && len(s.FollowedBy) == 0 && (m.Last == nil || m.Last.Status != s.Status) {
				m.Last, changed = a.snapshot(s), true
				if s.Status == "error" && m.Done == 0 {
					m.Done = time.Now().Unix()
				}
			}
		}
		if a.keepHours(ctx, all, time.Now()) {
			changed = true
		}
		if changed {
			_ = a.store.write()
		}
		a.store.mu.Unlock()
	}
}

// snapshot keeps what the list needs of a download that ended
func (a *App) snapshot(s Status) *Ended {
	t := a.view(s, nil)
	e := &Ended{Status: s.Status, Name: t.Name, Kind: t.Kind, Total: t.Total, Dir: s.Dir, Error: t.Error}
	for _, f := range s.Files {
		if f.Path != "" {
			e.Files = append(e.Files, f.Path)
		}
		for _, u := range f.URIs {
			if !slices.Contains(e.URIs, u.URI) {
				e.URIs = append(e.URIs, u.URI)
			}
		}
	}
	return e
}

// status rebuilds what aria2 said about a download it has forgotten since
func (e *Ended) status(gid string) Status {
	s := Status{GID: gid, Status: e.Status, Dir: e.Dir, TotalLength: strconv.FormatInt(e.Total, 10), CompletedLength: strconv.FormatInt(e.Total, 10), ErrorMessage: e.Error}
	if e.Kind == "bt" {
		s.InfoHash = "-"
	}
	var uris []URI
	for _, u := range e.URIs {
		uris = append(uris, URI{u})
	}
	for _, p := range e.Files {
		s.Files = append(s.Files, File{Path: p})
	}
	if len(s.Files) == 0 {
		s.Files = []File{{}}
	}
	s.Files[0].URIs = uris
	return s
}

var infoHash = regexp.MustCompile(`^[0-9a-f]{40}$`)

// dropMetadata removes the <info hash>.torrent that aria2 saves next to a magnet download, so a stopped download
// can carry on after a restart. It is no use once the download finished or was deleted, and would only clutter
// the user's folder.
func dropMetadata(s Status) {
	if !infoHash.MatchString(s.InfoHash) || s.Dir == "" {
		return
	}
	_ = os.Remove(path.Join(path.Clean(s.Dir), s.InfoHash+".torrent"))
}

// give hands a finished download's files, and the folders it made, to the owner of the folder they were saved in:
// in someone's own folder they are theirs, and in a shared folder they are like everything else there, so whoever
// may write in it can change them, over the network too
func give(s Status) {
	dir := path.Clean(s.Dir)
	uid, gid, ok := owner(dir)
	if !ok {
		return
	}
	for _, f := range s.Files {
		p := path.Clean(f.Path)
		if f.Path == "" || !strings.HasPrefix(p, dir+"/") {
			continue
		}
		for q := p; q != dir && strings.HasPrefix(q, dir+"/"); q = path.Dir(q) {
			_ = os.Lchown(q, uid, gid)
		}
	}
}

// owner is who owns a folder; the download engine's own account (root) doesn't count, so nothing is given to it
func owner(dir string) (uid, gid int, ok bool) {
	fi, err := os.Stat(dir)
	if err != nil {
		return 0, 0, false
	}
	st, isUnix := fi.Sys().(*syscall.Stat_t)
	if !isUnix || st.Uid == 0 {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}

// places lists the folders the user saved downloads to, and those of the downloads they see, sorted
func (a *App) places(w http.ResponseWriter, r *http.Request, u *User) {
	list, err := a.list(r.Context(), u)
	if err != nil {
		fail(w, http.StatusBadGateway, "The download engine isn't responding")
		return
	}
	a.store.mu.Lock()
	out := slices.Clone(a.store.Places[u.Name])
	a.store.mu.Unlock()
	for _, t := range list {
		if t.Dir != "" && !slices.Contains(out, t.Dir) {
			out = append(out, t.Dir)
		}
	}
	slices.Sort(out)
	reply(w, append([]string{}, out...))
}

// dropPlace takes a folder off the user's list, with the downloads they see in it, and those downloads' files when
// asked. Only what the downloads made is deleted: the folder and everything else in it stay.
func (a *App) dropPlace(w http.ResponseWriter, r *http.Request, u *User) {
	dir := path.Clean("/" + r.URL.Query().Get("path"))
	list, err := a.list(r.Context(), u)
	if err != nil {
		fail(w, http.StatusBadGateway, "The download engine isn't responding")
		return
	}
	files := r.URL.Query().Get("files") == "1"
	for _, t := range list {
		if t.Dir != dir {
			continue
		}
		if s, ok := a.owned(r.Context(), u, t.ID); ok {
			a.drop(r.Context(), s, files)
		}
	}
	a.store.mu.Lock()
	a.store.Places[u.Name] = slices.DeleteFunc(a.store.Places[u.Name], func(p string) bool { return p == dir })
	if err := a.store.write(); err != nil {
		slog.Error("saving", "err", err)
	}
	a.store.mu.Unlock()
	reply(w, map[string]bool{"ok": true})
}
