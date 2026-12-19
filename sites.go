package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Sites: the public BT sites a site manager knows, Prowlarr or Jackett (each keeps their rules up to date). This app
// checks which ones answer from here, and an admin ticks the ones to search; this app adds them to the manager or
// takes them out.

// Check is the last result of checking one site
type Check struct {
	OK  bool   `json:"ok"`
	MS  int64  `json:"ms"`
	Err string `json:"err,omitempty"`
	At  int64  `json:"at"`
}

// Site is one public site as the page shows it
type Site struct {
	ID    string   `json:"id"` // the manager's name for the site
	Name  string   `json:"name"`
	Desc  string   `json:"desc"`
	Kinds []string `json:"kinds"` // what it has, such as Movies or Anime
	Lang  string   `json:"lang"`
	URL   string   `json:"url"`
	On    bool     `json:"on"`  // added to the manager
	Src   string   `json:"src"` // the search source id of the manager it is in
	Check *Check   `json:"check,omitempty"`
}

// checking is how far each manager's check has got, by search source id; a manager missing from it isn't checking
type checking struct {
	mu   sync.Mutex
	runs map[string]*progress
}

type progress struct{ done, total int }

var siteClient = &http.Client{Timeout: 90 * time.Second}

func prowlarrCall(ctx context.Context, src Source, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	u, err := url.Parse(src.URL)
	if err != nil {
		return err
	}
	path, query, _ := strings.Cut(path, "?")
	u = u.JoinPath(path)
	u.RawQuery = query
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", src.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := siteClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if res.StatusCode >= 300 {
		var problems []struct {
			Message string `json:"errorMessage"`
		}
		if json.Unmarshal(data, &problems) == nil && len(problems) > 0 && problems[0].Message != "" {
			return errors.New(problems[0].Message)
		}
		return errors.New(res.Status)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// definition is one site's rules from Prowlarr, kept whole so it can be sent back to test or add the site
type definition map[string]any

func (d definition) str(k string) string { s, _ := d[k].(string); return s }

// publicSites lists Prowlarr's public BT site definitions, ready to test or add: their own address, magnets preferred
func publicSites(ctx context.Context, src Source) ([]definition, error) {
	var all []definition
	if err := prowlarrCall(ctx, src, http.MethodGet, "api/v1/indexer/schema", nil, &all); err != nil {
		return nil, err
	}
	out := []definition{}
	for _, d := range all {
		if d.str("privacy") != "public" || d.str("protocol") != "torrent" || d.str("definitionName") == "" {
			continue
		}
		urls, _ := d["indexerUrls"].([]any)
		if len(urls) == 0 {
			continue
		}
		fields, _ := d["fields"].([]any)
		for _, f := range fields {
			if m, ok := f.(map[string]any); ok {
				switch m["name"] {
				case "baseUrl":
					m["value"] = urls[0]
				case "torrentBaseSettings.preferMagnetUrl":
					m["value"] = true
				}
			}
		}
		d["appProfileId"] = 1
		d["enable"] = true
		out = append(out, d)
	}
	slices.SortFunc(out, func(x, y definition) int {
		return strings.Compare(strings.ToLower(x.str("name")), strings.ToLower(y.str("name")))
	})
	return out, nil
}

type added struct {
	ID         int    `json:"id"`
	Definition string `json:"definitionName"`
}

// siteTest checks one site
type siteTest struct {
	id  string
	run func(ctx context.Context) error
}

// sitesOf is what a site manager does for the Sites tab
type sitesOf interface {
	// sites lists the public sites, with On set
	sites(ctx context.Context) ([]Site, error)
	// tests lists a check for every public site
	tests(ctx context.Context) ([]siteTest, error)
	// save adds the sites in on and takes out the other public ones, and names the sites it couldn't change
	save(ctx context.Context, on []string) ([]string, error)
	// key is where a site's last check is kept, so two managers' sites of the same name don't share it
	key(id string) string
}

func (m manager) sitesOf() sitesOf {
	if m.Kind == "jackett" {
		return jackettSites{m.Source}
	}
	return prowlarrSites{m.Source}
}

type prowlarrSites struct{ src Source }

func (p prowlarrSites) key(id string) string { return id }

func (p prowlarrSites) sites(ctx context.Context) ([]Site, error) {
	defs, err := publicSites(ctx, p.src)
	var on []added
	if err == nil {
		err = prowlarrCall(ctx, p.src, http.MethodGet, "api/v1/indexer", nil, &on)
	}
	if err != nil {
		return nil, err
	}
	list := make([]Site, 0, len(defs))
	for _, d := range defs {
		id := d.str("definitionName")
		urls, _ := d["indexerUrls"].([]any)
		s := Site{ID: id, Name: d.str("name"), Desc: d.str("description"), Lang: d.str("language"), Kinds: kinds(d)}
		if len(urls) > 0 {
			s.URL, _ = urls[0].(string)
		}
		s.On = slices.ContainsFunc(on, func(x added) bool { return strings.EqualFold(x.Definition, id) })
		list = append(list, s)
	}
	return list, nil
}

func (p prowlarrSites) tests(ctx context.Context) ([]siteTest, error) {
	defs, err := publicSites(ctx, p.src)
	var have []definition
	if err == nil {
		err = prowlarrCall(ctx, p.src, http.MethodGet, "api/v1/indexer", nil, &have)
	}
	if err != nil {
		return nil, err
	}
	out := make([]siteTest, 0, len(defs))
	for _, d := range defs {
		id := d.str("definitionName")
		// a site already added is tested as it is saved in Prowlarr: testing a new copy fails as a duplicate name
		if j := slices.IndexFunc(have, func(h definition) bool { return strings.EqualFold(h.str("definitionName"), id) }); j >= 0 {
			d = have[j]
		}
		out = append(out, siteTest{id, func(ctx context.Context) error {
			return prowlarrCall(ctx, p.src, http.MethodPost, "api/v1/indexer/test", d, nil)
		}})
	}
	return out, nil
}

func (p prowlarrSites) save(ctx context.Context, want []string) ([]string, error) {
	defs, err := publicSites(ctx, p.src)
	var on []added
	if err == nil {
		err = prowlarrCall(ctx, p.src, http.MethodGet, "api/v1/indexer", nil, &on)
	}
	if err != nil {
		return nil, err
	}
	var jobs []func() error
	var names []string
	for _, d := range defs {
		id := d.str("definitionName")
		in := slices.Contains(want, id)
		i := slices.IndexFunc(on, func(x added) bool { return strings.EqualFold(x.Definition, id) })
		switch {
		case in && i < 0:
			// Prowlarr tests a site before adding it unless told not to; these were checked already
			jobs = append(jobs, func() error {
				return prowlarrCall(ctx, p.src, http.MethodPost, "api/v1/indexer?forceSave=true", d, nil)
			})
		case !in && i >= 0:
			jobs = append(jobs, func() error {
				return prowlarrCall(ctx, p.src, http.MethodDelete, fmt.Sprintf("api/v1/indexer/%d", on[i].ID), nil, nil)
			})
		default:
			continue
		}
		names = append(names, d.str("name"))
	}
	return runAll(jobs, names), nil
}

// runAll runs the jobs six at a time and names the ones that failed
func runAll(jobs []func() error, names []string) []string {
	var (
		mu     sync.Mutex
		failed = []string{}
		wg     sync.WaitGroup
		slots  = make(chan struct{}, 6)
	)
	for i, job := range jobs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if job() != nil {
				mu.Lock()
				failed = append(failed, names[i])
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return failed
}

// pick finds the manager the page names by its search source id
func (a *App) pick(ctx context.Context, id string) (manager, bool) {
	for _, m := range a.managers(ctx) {
		if m.ID == id {
			return m, true
		}
	}
	return manager{}, false
}

// sites lists the public sites of every manager together; the page puts sites of the same name in one row
func (a *App) sites(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.Admin {
		fail(w, http.StatusForbidden, "Only admins can change search sources")
		return
	}
	type named struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Kind  string `json:"kind"`
		Error string `json:"error,omitempty"` // it couldn't be reached
	}
	all := a.managers(r.Context())
	lists := make([][]Site, len(all))
	errs := make([]error, len(all))
	var wg sync.WaitGroup
	for i, m := range all {
		wg.Go(func() { lists[i], errs[i] = m.sitesOf().sites(r.Context()) })
	}
	wg.Wait()
	ms, sites := []named{}, []Site{}
	a.store.mu.Lock()
	for i, m := range all {
		n := named{ID: m.ID, Name: m.Name, Kind: m.Kind}
		if errs[i] != nil {
			n.Error = reach(m, errs[i])
		}
		ms = append(ms, n)
		of := m.sitesOf()
		for _, s := range lists[i] {
			s.Src, s.Check = m.ID, a.store.Checks[of.key(s.ID)]
			sites = append(sites, s)
		}
	}
	a.store.mu.Unlock()
	a.checks.mu.Lock()
	prog := map[string]any{"run": false}
	if len(a.checks.runs) > 0 {
		done, total := 0, 0
		for _, p := range a.checks.runs {
			done, total = done+p.done, total+p.total
		}
		prog = map[string]any{"run": true, "done": done, "total": total}
	}
	a.checks.mu.Unlock()
	reply(w, map[string]any{"managers": ms, "sites": sites, "checking": prog})
}

// reach says the manager can't be reached, unless it said why itself
func reach(m manager, err error) string {
	if errors.Is(err, errJackettPassword) {
		return err.Error()
	}
	return "Can't reach this search source"
}

// checkSites starts checking every public site of every manager in the background
func (a *App) checkSites(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.Admin {
		fail(w, http.StatusForbidden, "Only admins can change search sources")
		return
	}
	all := a.managers(r.Context())
	if len(all) == 0 {
		fail(w, http.StatusBadRequest, "Add Prowlarr or Jackett as a search source first")
		return
	}
	for _, m := range all {
		a.startChecks(m)
	}
	reply(w, map[string]bool{"ok": true})
}

func (a *App) startChecks(m manager) {
	a.checks.mu.Lock()
	if a.checks.runs[m.ID] != nil {
		a.checks.mu.Unlock()
		return
	}
	if a.checks.runs == nil {
		a.checks.runs = map[string]*progress{}
	}
	p := &progress{}
	a.checks.runs[m.ID] = p
	a.checks.mu.Unlock()
	go func() {
		defer func() {
			a.checks.mu.Lock()
			delete(a.checks.runs, m.ID)
			a.checks.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		of := m.sitesOf()
		list, err := of.tests(ctx)
		if err != nil {
			return
		}
		a.checks.mu.Lock()
		p.total = len(list)
		a.checks.mu.Unlock()
		jobs := make(chan siteTest)
		var wg sync.WaitGroup
		for range 6 {
			wg.Go(func() {
				for jb := range jobs {
					start := time.Now()
					err := jb.run(ctx)
					c := &Check{OK: err == nil, MS: time.Since(start).Milliseconds(), At: time.Now().Unix()}
					if err != nil {
						c.Err = shortErr(err.Error())
					}
					a.store.mu.Lock()
					if a.store.Checks == nil {
						a.store.Checks = map[string]*Check{}
					}
					a.store.Checks[of.key(jb.id)] = c
					a.store.mu.Unlock()
					a.checks.mu.Lock()
					p.done++
					a.checks.mu.Unlock()
				}
			})
		}
		for _, jb := range list {
			jobs <- jb
		}
		close(jobs)
		wg.Wait()
		a.store.mu.Lock()
		_ = a.store.write()
		a.store.mu.Unlock()
	}()
}

// shortErr keeps the first sentence of Prowlarr's message
func shortErr(s string) string {
	if i := strings.Index(s, ". "); i > 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

// saveSites makes the ticked sites the ones added to the manager; sites that aren't public are left alone
func (a *App) saveSites(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.Admin {
		fail(w, http.StatusForbidden, "Only admins can change search sources")
		return
	}
	var in struct {
		Src string   `json:"src"`
		On  []string `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	m, ok := a.pick(r.Context(), in.Src)
	if !ok {
		fail(w, http.StatusBadRequest, "Add Prowlarr or Jackett as a search source first")
		return
	}
	failed, err := m.sitesOf().save(r.Context(), in.On)
	if err != nil {
		fail(w, http.StatusBadGateway, reach(m, err))
		return
	}
	reply(w, map[string]any{"ok": len(failed) == 0, "failed": failed})
}

// recheck checks each manager's sites again once a day, so ones that went away or came back show it
func (a *App) recheck(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, m := range a.managers(ctx) {
			of := m.sitesOf()
			tests, err := of.tests(ctx)
			if err != nil || len(tests) == 0 {
				continue
			}
			a.store.mu.Lock()
			last := int64(0)
			for _, jb := range tests {
				if c := a.store.Checks[of.key(jb.id)]; c != nil {
					last = max(last, c.At)
				}
			}
			a.store.mu.Unlock()
			if last > 0 && time.Since(time.Unix(last, 0)) > 24*time.Hour {
				a.startChecks(m)
			}
		}
	}
}
