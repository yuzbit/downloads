package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Hit is one search result
type Hit struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Seeds  int    `json:"seeds"`
	Peers  int    `json:"peers"`
	Source string `json:"source"`
	When   int64  `json:"when,omitempty"`
	Link   string `json:"link"`             // a magnet or an address of a .torrent file
	Page   string `json:"page,omitempty"`   // the result's page on its site
	Poster string `json:"poster,omitempty"` // a picture of what it is
	Cats   []int  `json:"-"`                // the Newznab categories the site gave it, for the content filter
}

func urlUnescape(s string) (string, error) { return url.QueryUnescape(s) }

type rss struct {
	Items []struct {
		Title     string `xml:"title"`
		Size      int64  `xml:"size"`
		Link      string `xml:"link"`
		PubDate   string `xml:"pubDate"`
		Indexer   string `xml:"jackettindexer"`
		Prowlarr  string `xml:"prowlarrindexer"`
		Enclosure struct {
			URL    string `xml:"url,attr"`
			Length int64  `xml:"length,attr"`
		} `xml:"enclosure"`
		Attrs []struct {
			Name  string `xml:"name,attr"`
			Value string `xml:"value,attr"`
		} `xml:"attr"`
	} `xml:"channel>item"`
}

var searchClient = &http.Client{Timeout: 20 * time.Second}

// siteWait is how long a search waits for each site in Prowlarr
const siteWait = 12 * time.Second

// query asks one source: a Torznab address, or a bare Prowlarr address, which searches every site picked in Prowlarr
func query(ctx context.Context, src Source, q string) ([]Hit, error) {
	u, err := url.Parse(src.URL)
	if err != nil {
		return nil, err
	}
	if strings.Trim(u.Path, "/") == "" {
		return managerSearch(ctx, src, u, q)
	}
	v := u.Query()
	v.Set("t", "search")
	v.Set("q", q)
	if src.APIKey != "" {
		v.Set("apikey", src.APIKey)
	}
	u.RawQuery = v.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := searchClient.Do(req)
	if err != nil {
		return nil, bare(err)
	}
	defer res.Body.Close()
	var feed rss
	if err := xml.NewDecoder(http.MaxBytesReader(nil, res.Body, 8<<20)).Decode(&feed); err != nil {
		return nil, err
	}
	out := make([]Hit, 0, len(feed.Items))
	for _, it := range feed.Items {
		h := Hit{Name: it.Title, Size: it.Size, Source: src.Name, Link: it.Link}
		if h.Size == 0 {
			h.Size = it.Enclosure.Length
		}
		if it.Enclosure.URL != "" {
			h.Link = it.Enclosure.URL
		}
		if n := strings.TrimSpace(it.Indexer + it.Prowlarr); n != "" {
			h.Source = n
		}
		for _, a := range it.Attrs {
			n, _ := strconv.Atoi(a.Value)
			switch a.Name {
			case "seeders":
				h.Seeds = n
			case "category":
				h.Cats = append(h.Cats, n)
			case "peers":
				h.Peers = n
			case "magneturl":
				if a.Value != "" {
					h.Link = a.Value
				}
			case "size":
				if h.Size == 0 {
					h.Size, _ = strconv.ParseInt(a.Value, 10, 64)
				}
			}
		}
		if t, err := time.Parse(time.RFC1123Z, it.PubDate); err == nil {
			h.When = t.Unix()
		}
		if h.Link != "" {
			out = append(out, h)
		}
	}
	return out, nil
}

type prowlarrHit struct {
	Title    string `json:"title"`
	Size     int64  `json:"size"`
	Seeders  int    `json:"seeders"`
	Leechers int    `json:"leechers"`
	Indexer  string `json:"indexer"`
	Magnet   string `json:"magnetUrl"`
	Download string `json:"downloadUrl"`
	Date     string `json:"publishDate"`
	Protocol string `json:"protocol"`
	Info     string `json:"infoUrl"`
	Poster   string `json:"posterUrl"`
	IMDb     int    `json:"imdbId"`
	Cats     []struct {
		ID int `json:"id"`
	} `json:"categories"`
}

// part is one site, or one Torznab address, to search
type part struct {
	name string
	run  func(context.Context) ([]Hit, error)
}

// prowlarrParts lists every enabled site in Prowlarr, to be searched separately and at once. Prowlarr's own search
// over all sites answers only when the slowest site does, so one slow or blocked site would hold back every result.
func prowlarrParts(ctx context.Context, src Source, u *url.URL, q string) ([]part, error) {
	var sites []struct {
		ID     int    `json:"id"`
		Name   string `json:"name"`
		Enable bool   `json:"enable"`
	}
	if err := prowlarrGet(ctx, src, u, "api/v1/indexer", nil, &sites); err != nil {
		return nil, err
	}
	out := []part{}
	for _, site := range sites {
		if !site.Enable {
			continue
		}
		out = append(out, part{site.Name, func(ctx context.Context) ([]Hit, error) {
			// a site that hasn't answered by now is left out, so one slow site doesn't hold up the search
			ctx, cancel := context.WithTimeout(ctx, siteWait)
			defer cancel()
			var list []prowlarrHit
			if err := prowlarrGet(ctx, src, u, "api/v1/search", url.Values{"query": {q}, "type": {"search"}, "limit": {"100"}, "indexerIds": {strconv.Itoa(site.ID)}}, &list); err != nil {
				return nil, err
			}
			return prowlarrHits(src, list), nil
		}})
	}
	return out, nil
}

// managerParts lists a search of each site added to a Prowlarr or Jackett source
func managerParts(ctx context.Context, src Source, u *url.URL, q string) ([]part, error) {
	kind, err := managerKind(ctx, src)
	if err != nil {
		return nil, err
	}
	if kind == "jackett" {
		return jackettParts(ctx, src, u, q)
	}
	return prowlarrParts(ctx, src, u, q)
}

// parts lists what to search for q: each site of a Prowlarr or Jackett source, and each Torznab address
func parts(ctx context.Context, srcs []Source, q string) []part {
	var out []part
	for _, s := range srcs {
		if u, err := url.Parse(s.URL); err == nil && strings.Trim(u.Path, "/") == "" {
			ps, err := managerParts(ctx, s, u, q)
			if err != nil {
				out = append(out, part{s.Name, func(context.Context) ([]Hit, error) { return nil, err }})
			}
			out = append(out, ps...)
			continue
		}
		out = append(out, part{s.Name, func(ctx context.Context) ([]Hit, error) { return query(ctx, s, q) }})
	}
	return out
}

// relevant keeps the results that have to do with q. Some sites can't search for some text, Chinese above all,
// and answer with what's popular instead, or match loosely on other words; those would bury the real results, which
// tend to have fewer seeds. Only the matching results stay.
// A result matches when its title has every word of q. A word in Latin letters must be there as it is; of a word in
// Chinese or Japanese longer than three characters, at least half of its characters must be, so a title in
// traditional characters (中國好聲音 for 中国好声音) still counts; a shorter one must be there as it is.
func relevant(hits []Hit, q string) []Hit {
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 {
		return hits
	}
	keep := []Hit{}
	for _, h := range hits {
		title := strings.ToLower(h.Name)
		if !slices.ContainsFunc(words, func(w string) bool { return !matches(title, w) }) {
			keep = append(keep, h)
		}
	}
	return keep
}

func matches(title, word string) bool {
	var wide []rune
	for _, r := range word {
		if unicode.Is(unicode.Han, r) || unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			wide = append(wide, r)
		}
	}
	if len(wide) <= 3 { // a short word as it is: its characters scattered over a title mean nothing
		return strings.Contains(title, word)
	}
	n := 0
	for _, r := range wide {
		if strings.ContainsRune(title, r) {
			n++
		}
	}
	return n*2 >= len(wide)
}

// runParts searches all parts, a few at a time, and hands over each one's results as soon as it has them
func runParts(ctx context.Context, ps []part, got func(name string, hits []Hit, err error)) {
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		slots = make(chan struct{}, 12)
	)
	for _, p := range ps {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			hits, err := p.run(ctx)
			mu.Lock()
			defer mu.Unlock()
			got(p.name, hits, err)
		})
	}
	wg.Wait()
}

// prowlarr searches all of Prowlarr's sites; it fails only when none of them answers
func managerSearch(ctx context.Context, src Source, u *url.URL, q string) ([]Hit, error) {
	ps, err := managerParts(ctx, src, u, q)
	if err != nil {
		return nil, err
	}
	out, ok, last := []Hit{}, false, error(nil)
	runParts(ctx, ps, func(_ string, hits []Hit, err error) {
		if err != nil {
			last = err
			return
		}
		ok = true
		out = append(out, hits...)
	})
	if !ok && last != nil {
		return nil, last
	}
	return out, nil
}

func prowlarrGet(ctx context.Context, src Source, base *url.URL, path string, query url.Values, v any) error {
	u := base.JoinPath(path)
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", src.APIKey)
	res, err := searchClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	return json.NewDecoder(http.MaxBytesReader(nil, res.Body, 16<<20)).Decode(v)
}

// web keeps an address only when it is a web page, so nothing else ends up in a link or a picture
func web(s string) string {
	if u, err := url.Parse(s); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		return s
	}
	return ""
}

func prowlarrHits(src Source, list []prowlarrHit) []Hit {
	out := make([]Hit, 0, len(list))
	for _, it := range list {
		if it.Protocol != "" && it.Protocol != "torrent" {
			continue
		}
		h := Hit{Name: it.Title, Size: it.Size, Seeds: it.Seeders, Peers: it.Seeders + it.Leechers, Source: it.Indexer, Link: it.Magnet, Page: web(it.Info), Poster: web(it.Poster)}
		for _, c := range it.Cats {
			h.Cats = append(h.Cats, c.ID)
		}
		if h.Poster == "" && it.IMDb > 0 {
			h.Poster = imdbPoster(it.IMDb)
		}
		if h.Link == "" {
			h.Link = it.Download
		}
		if h.Source == "" {
			h.Source = src.Name
		}
		if t, err := time.Parse(time.RFC3339, it.Date); err == nil {
			h.When = t.Unix()
		}
		if h.Link != "" {
			out = append(out, h)
		}
	}
	return out
}

// fromSource fetches a search result's download address when it belongs to a search source. Such an address
// answers with a redirect to a magnet or with the .torrent file itself; handed to aria2 as it is, a redirect to
// a magnet would be saved as a web page. ours is false for any other address, which aria2 downloads directly.
func (a *App) fromSource(ctx context.Context, link string) (magnet string, torrent []byte, ours bool, err error) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", nil, false, nil
	}
	a.store.mu.Lock()
	for _, s := range a.store.Sources {
		if p, e := url.Parse(s.URL); e == nil && strings.EqualFold(p.Host, u.Host) {
			ours = true
		}
	}
	a.store.mu.Unlock()
	if !ours {
		return "", nil, false, nil
	}
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for range 5 { // a site may pass it on a few times
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return "", nil, true, err
		}
		res, err := client.Do(req)
		if err != nil {
			return "", nil, true, err
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 10<<20))
		res.Body.Close()
		if err != nil {
			return "", nil, true, err
		}
		if res.StatusCode >= 300 && res.StatusCode < 400 {
			next, err := res.Location()
			if err != nil {
				return "", nil, true, err
			}
			if next.Scheme == "magnet" {
				return next.String(), nil, true, nil
			}
			link = next.String()
			continue
		}
		if res.StatusCode == http.StatusOK && len(body) > 0 && body[0] == 'd' && bytes.Contains(body, []byte("4:info")) {
			return "", body, true, nil
		}
		return "", nil, true, errors.New("not a torrent: " + res.Status)
	}
	return "", nil, true, errors.New("too many redirects")
}

// search streams results as server-sent events: first how many sites will be searched, then each site's results
// the moment it answers, then the end. The page shows results as they come instead of waiting for the slowest site.
func (a *App) search(w http.ResponseWriter, r *http.Request, u *User) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	a.store.mu.Lock()
	srcs := slices.Clone(a.store.Sources)
	a.store.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	flush := http.NewResponseController(w)
	send := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = w.Write([]byte("data: "))
		_, _ = w.Write(b)
		_, _ = w.Write([]byte("\n\n"))
		_ = flush.Flush()
	}
	var ps []part
	if q != "" {
		ps = parts(r.Context(), srcs, q)
	}
	send(map[string]int{"total": len(ps)})
	art := make(chan []subject, 1) // looked up beside the sites, which take longer
	go func() {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if wide(q) {
			art <- bangumi(ctx, q)
		} else {
			art <- nil
		}
	}()
	var subs []subject
	looked := false
	filter := a.filter().matcher()
	runParts(r.Context(), ps, func(name string, hits []Hit, err error) {
		if err != nil {
			send(map[string]any{"site": name, "failed": true})
			return
		}
		if !looked {
			subs, looked = <-art, true
		}
		kept, hidden := filter.keep(relevant(hits, q))
		send(map[string]any{"site": name, "hits": withArt(kept, subs, q), "hidden": hidden})
	})
	send(map[string]bool{"end": true})
}

// sources lists the search sources; the API keys are never sent back. Admins also get the sign-in this app gave a
// manager installed beside it, to open it.
func (a *App) sources(w http.ResponseWriter, r *http.Request, u *User) {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	out := []map[string]any{}
	for _, s := range a.store.Sources {
		m := map[string]any{"id": s.ID, "name": s.Name, "url": s.URL, "hasKey": s.APIKey != ""}
		if u.Admin && s.Password != "" {
			m["user"], m["password"] = s.User, s.Password
		}
		out = append(out, m)
	}
	reply(w, out)
}

// saveSources replaces the list; an empty key keeps the one saved before. Admins only.
func (a *App) saveSources(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.Admin {
		fail(w, http.StatusForbidden, "Only admins can change search sources")
		return
	}
	var in []Source
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	for i := range in {
		in[i].Name, in[i].URL = strings.TrimSpace(in[i].Name), strings.TrimSpace(in[i].URL)
		p, err := url.Parse(in[i].URL)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
			fail(w, http.StatusBadRequest, "A source address must start with http:// or https://")
			return
		}
		if in[i].Name == "" {
			in[i].Name = p.Host
		}
		if in[i].ID == "" {
			in[i].ID = randomText(6)
		}
		// the sign-in can't be changed here: it is kept from before, while the address stays the same
		in[i].User, in[i].Password = "", ""
		if j := slices.IndexFunc(a.store.Sources, func(s Source) bool { return s.ID == in[i].ID }); j >= 0 {
			if in[i].APIKey == "" {
				in[i].APIKey = a.store.Sources[j].APIKey
			}
			if a.store.Sources[j].URL == in[i].URL {
				in[i].User, in[i].Password = a.store.Sources[j].User, a.store.Sources[j].Password
			}
		}
	}
	a.store.Sources = in
	if err := a.store.write(); err != nil {
		fail(w, http.StatusInternalServerError, "Can't save")
		return
	}
	reply(w, map[string]bool{"ok": true})
}
