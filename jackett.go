package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// A manager is a search source given by its bare address that runs the sites itself: Prowlarr or Jackett.
type manager struct {
	Source
	Kind string // "prowlarr" or "jackett"
}

// kindOf remembers what each bare address turned out to be
var kindOf sync.Map

// managerKind tells Prowlarr from Jackett: Jackett answers its own Torznab path with XML, even without a key
func managerKind(ctx context.Context, src Source) (string, error) {
	if k, ok := kindOf.Load(src.URL); ok {
		return k.(string), nil
	}
	u, err := url.Parse(src.URL)
	if err != nil {
		return "", err
	}
	u = u.JoinPath("api/v2.0/indexers/all/results/torznab/api")
	u.RawQuery = "t=caps"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	res, err := searchClient.Do(req)
	if err != nil {
		return "", bare(err)
	}
	defer res.Body.Close()
	head, _ := io.ReadAll(io.LimitReader(res.Body, 64))
	kind := "prowlarr"
	if res.StatusCode == http.StatusOK && bytes.HasPrefix(bytes.TrimSpace(head), []byte("<?xml")) {
		kind = "jackett"
	}
	kindOf.Store(src.URL, kind)
	return kind, nil
}

// managers lists the search sources that are Prowlarr or Jackett, leaving out ones that can't be reached to tell
func (a *App) managers(ctx context.Context) []manager {
	a.store.mu.Lock()
	var bares []Source
	for _, s := range a.store.Sources {
		if u, err := url.Parse(s.URL); err == nil && strings.Trim(u.Path, "/") == "" {
			bares = append(bares, s)
		}
	}
	a.store.mu.Unlock()
	out := []manager{}
	for _, s := range bares {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		k, err := managerKind(ctx, s)
		cancel()
		if err != nil {
			k = "prowlarr" // the page then says it can't be reached
		}
		out = append(out, manager{s, k})
	}
	return out
}

// bare drops the address from a failed request's error, as it may hold the key
func bare(err error) error {
	if ue := (*url.Error)(nil); errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

var errJackettPassword = errors.New("Jackett has an admin password: remove it in Jackett so its sites can be managed here")

// jackettAPI calls the parts of Jackett that need its web sign-in, which it gives freely while it has no admin password,
// or with the password saved with the source
type jackettAPI struct {
	base *url.URL
	c    *http.Client
}

func newJackett(ctx context.Context, src Source) (*jackettAPI, error) {
	base, err := url.Parse(src.URL)
	if err != nil {
		return nil, err
	}
	jar, _ := cookiejar.New(nil)
	j := &jackettAPI{base, &http.Client{Timeout: 90 * time.Second, Jar: jar}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.JoinPath("UI/Dashboard").String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := j.c.Do(req)
	if err != nil {
		return nil, bare(err)
	}
	res.Body.Close()
	if strings.HasSuffix(strings.ToLower(res.Request.URL.Path), "/ui/login") {
		if src.Password == "" {
			return nil, errJackettPassword
		}
		if ok, err := jackettSignIn(ctx, j.c, base, src.Password); err != nil {
			return nil, err
		} else if !ok {
			return nil, errJackettPassword
		}
	}
	return j, nil
}

func (j *jackettAPI) call(ctx context.Context, method, path string, body []byte, out any) error {
	path, query, _ := strings.Cut(path, "?")
	u := j.base.JoinPath(path)
	u.RawQuery = query
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := j.c.Do(req)
	if err != nil {
		return bare(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return errors.New(jackettErr(e.Error))
		}
		return errors.New(res.Status)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// jackettErr keeps the reason from Jackett's message, which names the site, repeats itself and may hold a whole page
func jackettErr(s string) string {
	if i := strings.Index(s, "): "); i > 0 && strings.HasPrefix(s, "Exception (") {
		s = s[i+3:]
	}
	s, _, _ = strings.Cut(s, "\n")
	s, _, _ = strings.Cut(s, " Response=")
	if i := strings.Index(s, ": "); i > 0 && strings.HasPrefix(s[i+2:], s[:i]) {
		s = s[:i]
	}
	return s
}

type jackettIndexer struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Desc       string `json:"description"`
	Type       string `json:"type"`
	Configured bool   `json:"configured"`
	Link       string `json:"site_link"`
	Language   string `json:"language"`
	Caps       []struct {
		ID string `json:"ID"`
	} `json:"caps"`
}

type jackettSites struct{ src Source }

func (j jackettSites) key(id string) string { return "jackett/" + id }

// public signs in and lists Jackett's public sites by name
func (j jackettSites) public(ctx context.Context) (*jackettAPI, []jackettIndexer, error) {
	api, err := newJackett(ctx, j.src)
	if err != nil {
		return nil, nil, err
	}
	var all []jackettIndexer
	if err := api.call(ctx, http.MethodGet, "api/v2.0/indexers?configured=false", nil, &all); err != nil {
		return nil, nil, err
	}
	out := slices.DeleteFunc(all, func(x jackettIndexer) bool { return x.Type != "public" })
	slices.SortFunc(out, func(x, y jackettIndexer) int {
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return api, out, nil
}

func (j jackettSites) sites(ctx context.Context) ([]Site, error) {
	_, list, err := j.public(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Site, 0, len(list))
	for _, x := range list {
		out = append(out, Site{ID: x.ID, Name: x.Name, Desc: x.Desc, Lang: x.Language, URL: x.Link, On: x.Configured, Kinds: jackettKinds(x)})
	}
	return out, nil
}

// jackettKinds puts Jackett's flat category list in the shape of a Prowlarr definition, so kinds reads it the same way
func jackettKinds(x jackettIndexer) []string {
	var cats []any
	at := map[int]map[string]any{}
	for _, c := range x.Caps {
		id := 0
		for _, r := range c.ID {
			if r < '0' || r > '9' {
				id = -1
				break
			}
			id = id*10 + int(r-'0')
		}
		if id <= 0 || id >= 100000 {
			continue
		}
		top := id / 1000 * 1000
		m := at[top]
		if m == nil {
			m = map[string]any{"id": float64(top), "subCategories": []any{}}
			at[top] = m
			cats = append(cats, m)
		}
		if id != top {
			m["subCategories"] = append(m["subCategories"].([]any), map[string]any{"id": float64(id)})
		}
	}
	return kinds(definition{"capabilities": map[string]any{"categories": cats}})
}

func (j jackettSites) tests(ctx context.Context) ([]siteTest, error) {
	api, list, err := j.public(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]siteTest, 0, len(list))
	for _, x := range list {
		// Jackett runs a real search on the site, added or not
		out = append(out, siteTest{x.ID, func(ctx context.Context) error {
			return api.call(ctx, http.MethodPost, "api/v2.0/indexers/"+url.PathEscape(x.ID)+"/test", nil, nil)
		}})
	}
	return out, nil
}

func (j jackettSites) save(ctx context.Context, want []string) ([]string, error) {
	api, list, err := j.public(ctx)
	if err != nil {
		return nil, err
	}
	var jobs []func() error
	var names []string
	for _, x := range list {
		in := slices.Contains(want, x.ID)
		path := "api/v2.0/indexers/" + url.PathEscape(x.ID)
		switch {
		case in && !x.Configured:
			// a public site needs no settings: send back the ones it comes with
			jobs = append(jobs, func() error {
				var cfg json.RawMessage
				if err := api.call(ctx, http.MethodGet, path+"/config", nil, &cfg); err != nil {
					return err
				}
				return api.call(ctx, http.MethodPost, path+"/config", cfg, nil)
			})
		case !in && x.Configured:
			jobs = append(jobs, func() error { return api.call(ctx, http.MethodDelete, path, nil, nil) })
		default:
			continue
		}
		names = append(names, x.Name)
	}
	return runAll(jobs, names), nil
}

// jackettParts lists a search of each site added to Jackett, through its Torznab address, which needs only the key
func jackettParts(ctx context.Context, src Source, u *url.URL, q string) ([]part, error) {
	list := u.JoinPath("api/v2.0/indexers/all/results/torznab/api")
	list.RawQuery = url.Values{"t": {"indexers"}, "configured": {"true"}, "apikey": {src.APIKey}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, list.String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := searchClient.Do(req)
	if err != nil {
		return nil, bare(err)
	}
	defer res.Body.Close()
	var doc struct {
		XMLName  xml.Name
		Desc     string `xml:"description,attr"`
		Indexers []struct {
			ID    string `xml:"id,attr"`
			Title string `xml:"title"`
		} `xml:"indexer"`
	}
	if err := xml.NewDecoder(http.MaxBytesReader(nil, res.Body, 8<<20)).Decode(&doc); err != nil {
		return nil, errors.New(res.Status)
	}
	if doc.XMLName.Local == "error" {
		return nil, errors.New(doc.Desc)
	}
	out := []part{}
	for _, x := range doc.Indexers {
		site := Source{Name: x.Title, URL: u.JoinPath("api/v2.0/indexers", x.ID, "results/torznab/api").String(), APIKey: src.APIKey}
		out = append(out, part{x.Title, func(ctx context.Context) ([]Hit, error) {
			ctx, cancel := context.WithTimeout(ctx, siteWait)
			defer cancel()
			return query(ctx, site, q)
		}})
	}
	return out, nil
}
