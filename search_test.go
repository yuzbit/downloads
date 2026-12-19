package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// A bare address is searched through Prowlarr's own API, with the key in a header, one enabled site at a time:
// a site that fails is left out and the others still answer.
func TestProwlarr(t *testing.T) {
	var asked sync.Map
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			http.Error(w, "bad", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/v1/indexer" {
			w.Write([]byte(`[{"id":1,"enable":true},{"id":2,"enable":false},{"id":3,"enable":true}]`))
			return
		}
		id := r.URL.Query().Get("indexerIds")
		asked.Store(id, true)
		if r.URL.Path != "/api/v1/search" || r.URL.Query().Get("query") != "ubuntu" || id == "3" {
			http.Error(w, "slow site", http.StatusInternalServerError)
			return
		}
		w.Write([]byte(`[{"title":"ubuntu.iso","size":5,"seeders":7,"leechers":2,"indexer":"Site","magnetUrl":"magnet:?xt=1","publishDate":"2026-12-01T10:00:00Z","protocol":"torrent"},
			{"title":"nzb","protocol":"usenet","downloadUrl":"http://x"},
			{"title":"file","seeders":1,"downloadUrl":"http://x/a.torrent","protocol":"torrent"}]`))
	}))
	defer srv.Close()
	hits, err := query(t.Context(), Source{Name: "P", URL: srv.URL, APIKey: "k"}, "ubuntu")
	if err != nil || len(hits) != 2 {
		t.Fatalf("err %v hits %+v", err, hits)
	}
	if h := hits[0]; h.Link != "magnet:?xt=1" || h.Seeds != 7 || h.Peers != 9 || h.Source != "Site" || h.When == 0 {
		t.Errorf("first %+v", h)
	}
	if h := hits[1]; h.Link != "http://x/a.torrent" || h.Source != "P" {
		t.Errorf("second %+v", h)
	}
	if _, ok := asked.Load("2"); ok {
		t.Error("a disabled site was searched")
	}
	if _, ok := asked.Load("3"); !ok {
		t.Error("site 3 wasn't searched")
	}
	if _, err := query(t.Context(), Source{URL: srv.URL, APIKey: "wrong"}, "ubuntu"); err == nil {
		t.Error("wrong key should fail")
	}
}

// A search source's download address is fetched here: a redirect to a magnet gives the magnet, a body gives the torrent.
func TestFromSource(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/m":
			http.Redirect(w, r, "magnet:?xt=urn:btih:abc", http.StatusMovedPermanently)
		case "/hop":
			http.Redirect(w, r, "/t", http.StatusFound)
		case "/t":
			w.Write([]byte("d8:announce3:x4:infod4:name1:aee"))
		default:
			w.Write([]byte("<!doctype html>"))
		}
	}))
	defer srv.Close()
	a := &App{store: &Store{}}
	a.store.Sources = []Source{{URL: srv.URL}}
	if m, _, ours, err := a.fromSource(t.Context(), srv.URL+"/m"); !ours || err != nil || m != "magnet:?xt=urn:btih:abc" {
		t.Errorf("magnet %q %v %v", m, ours, err)
	}
	if _, b, _, err := a.fromSource(t.Context(), srv.URL+"/hop"); err != nil || !strings.HasPrefix(string(b), "d8:") {
		t.Errorf("torrent %q %v", b, err)
	}
	if _, _, ours, err := a.fromSource(t.Context(), srv.URL+"/page"); !ours || err == nil {
		t.Errorf("a web page must fail: %v %v", ours, err)
	}
	if _, _, ours, _ := a.fromSource(t.Context(), "https://example.com/file.iso"); ours {
		t.Error("other addresses go to aria2 as they are")
	}
}

// The .torrent aria2 saves for a magnet goes when the download is done with; anything else in the folder stays.
func TestDropMetadata(t *testing.T) {
	dir := t.TempDir()
	h := "4a3f5e08bcef825718eda30637230585e3330599"
	for _, n := range []string{h + ".torrent", "keep.torrent"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("d"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dropMetadata(Status{Dir: dir, InfoHash: "../keep"})
	dropMetadata(Status{Dir: dir, InfoHash: h})
	if _, err := os.Stat(filepath.Join(dir, h+".torrent")); !os.IsNotExist(err) {
		t.Error("the saved .torrent is still there")
	}
	if _, err := os.Stat(filepath.Join(dir, "keep.torrent")); err != nil {
		t.Error("another file was removed")
	}
}

// Search answers as a stream: how many sites, then each site as it answers (a failing one says so), then the end.
func TestSearchStream(t *testing.T) {
	old := bangumiURL
	bangumiURL = "http://127.0.0.1:1" // no pictures, and no call to the real Bangumi
	defer func() { bangumiURL = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/indexer" {
			w.Write([]byte(`[{"id":1,"name":"Good","enable":true},{"id":2,"name":"Bad","enable":true}]`))
			return
		}
		if r.URL.Query().Get("indexerIds") == "2" {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`[{"title":"a","seeders":3,"magnetUrl":"magnet:?xt=1","protocol":"torrent"}]`))
	}))
	defer srv.Close()
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.Sources = []Source{{ID: "p", Name: "Prowlarr", URL: srv.URL, APIKey: "k"}}
	a := &App{store: st}
	rec := httptest.NewRecorder()
	a.search(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=a", nil), &User{Name: "u"})
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	var events []map[string]any
	for _, line := range strings.Split(rec.Body.String(), "\n\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			var e map[string]any
			if err := json.Unmarshal([]byte(data), &e); err != nil {
				t.Fatal(err)
			}
			events = append(events, e)
		}
	}
	if len(events) != 4 || events[0]["total"] != float64(2) || events[3]["end"] != true {
		t.Fatalf("events %v", events)
	}
	got := map[string]any{}
	for _, e := range events[1:3] {
		if e["failed"] == true {
			got[e["site"].(string)] = "failed"
		} else {
			got[e["site"].(string)] = len(e["hits"].([]any))
		}
	}
	if got["Good"] != 1 || got["Bad"] != "failed" {
		t.Errorf("sites %v", got)
	}
}

// What a download made: its one file, or the single top folder of a torrent; nothing when spread over several.
func TestMade(t *testing.T) {
	one := Status{Dir: "/d", Files: []File{{Path: "/d/a.iso"}}}
	folder := Status{Dir: "/d", Files: []File{{Path: "/d/show/1.mkv"}, {Path: "/d/show/sub/2.ass"}}}
	spread := Status{Dir: "/d", Files: []File{{Path: "/d/a"}, {Path: "/d/b"}}}
	none := Status{Dir: "/d", Files: []File{{}}}
	if made(one) != "/d/a.iso" || made(folder) != "/d/show" || made(spread) != "" || made(none) != "" {
		t.Errorf("%q %q %q %q", made(one), made(folder), made(spread), made(none))
	}
}

// Only results that have to do with the search stay.
func TestRelevant(t *testing.T) {
	hits := func(names ...string) []Hit {
		out := []Hit{}
		for _, n := range names {
			out = append(out, Hit{Name: n})
		}
		return out
	}
	names := func(hs []Hit) string {
		var out []string
		for _, h := range hs {
			out = append(out, h.Name)
		}
		return strings.Join(out, ",")
	}
	cases := []struct {
		q    string
		hits []Hit
		want string
	}{
		{"中国好声音", hits("You.Can.See.Everything", "The Odyssey"), ""},
		{"中国好声音", hits("a", "b", "c", "d", "[BYG-RAWS][中国好声音 2020]"), "[BYG-RAWS][中国好声音 2020]"},
		{"中国好声音", hits("中國好聲音 第二季", "Voice of China"), "中國好聲音 第二季"},
		{"中国好声音", hits("中文字幕 合集"), ""},
		{"ubuntu 26.04", hits("Some Movie", "ubuntu-26.04-desktop-amd64.iso"), "ubuntu-26.04-desktop-amd64.iso"},
		{"Ubuntu", hits("UBUNTU server"), "UBUNTU server"},
		{"odyssey", hits("Batman"), ""},
		{"三体", hits("三四郎", "无职转生 第三季", "三体 第一季"), "三体 第一季"},
		{"三体", hits("[寝取られ三四郎] ナースの職場体験"), ""},
		{"the odyssey", hits("The Batman", "The Odyssey (2026)", "Theory"), "The Odyssey (2026)"},
		{"anything", hits(), ""},
	}
	for _, c := range cases {
		if got := names(relevant(c.hits, c.q)); got != c.want {
			t.Errorf("relevant(%q) = %q, want %q", c.q, got, c.want)
		}
	}
}

// Results get the picture their site gives, an IMDb poster, or the cover of the Bangumi entry their name matches.
func TestArt(t *testing.T) {
	bgm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("User-Agent") == "" {
			http.Error(w, "no", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"data":[
			{"name":"中国好声音 第四季","name_cn":"","images":{"small":"https://img/4"}},
			{"name":"中国好声音","name_cn":"","images":{"small":"https://img/1"}},
			{"name":"No cover","name_cn":"","images":{"small":""}},
			{"name":"Shingeki no Kyojin","name_cn":"进击的巨人","images":{"small":"https://img/aot"}}]}`))
	}))
	defer bgm.Close()
	old := bangumiURL
	bangumiURL = bgm.URL
	defer func() { bangumiURL = old }()

	subs := bangumi(t.Context(), "中国好声音")
	if len(subs) != 3 || subs[2].Names[0] != "进击的巨人" {
		t.Fatalf("subjects %+v", subs)
	}
	subs = append(subs, subject{Names: []string{"中国好声音2022"}, Cover: "https://img/2022"}, subject{Names: []string{"Odyssey"}, Cover: "https://img/game"})
	hits := withArt([]Hit{
		{Name: "中国好声音 第四季 第九期"},
		{Name: "中国好声音 第4季 第九期"},
		{Name: "[VCB] Shingeki no Kyojin S01"},
		{Name: "Own picture", Poster: "https://site/p.jpg"},
		{Name: "中国好声音2022 第一期"},
	}, subs, "中国好声音")
	want := []string{"https://img/4", "https://img/1", "https://img/aot", "https://site/p.jpg", "https://img/2022"}
	for i, h := range hits {
		if h.Poster != want[i] {
			t.Errorf("%s: poster %q, want %q", h.Name, h.Poster, want[i])
		}
	}
	// a search not in Chinese or Japanese gets no Bangumi pictures: its names look alike only by chance
	if h := withArt([]Hit{{Name: "The Odyssey 2026"}}, subs, "the odyssey"); h[0].Poster != "" {
		t.Errorf("the odyssey got %q", h[0].Poster)
	}
	// a longer entry name is matched as it is, not by some of its characters
	long := []subject{{Names: []string{"流浪地球"}, Cover: "https://img/film"}, {Names: []string{"流浪地球2：再次冒险"}, Cover: "https://img/cartoon"}}
	if h := withArt([]Hit{{Name: "流浪地球 2019 国语中字"}}, long, "流浪地球"); h[0].Poster != "https://img/film" {
		t.Errorf("流浪地球 got %q", h[0].Poster)
	}

	got := prowlarrHits(Source{}, []prowlarrHit{
		{Title: "A", Magnet: "magnet:?a", IMDb: 7605074, Info: "https://site/a"},
		{Title: "B", Magnet: "magnet:?b", Poster: "javascript:alert(1)", Info: "ftp://x"},
	})
	if got[0].Poster != "https://images.metahub.space/poster/small/tt7605074/img" || got[0].Page != "https://site/a" {
		t.Errorf("A: %+v", got[0])
	}
	if got[1].Poster != "" || got[1].Page != "" {
		t.Errorf("B: %+v", got[1])
	}
}

// Finished files go to the owner of the folder they were saved in.
func TestGive(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "show", "s1"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "show", "s1", "e1.mkv")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	uid, gid, ok := owner(dir)
	if !ok || uid != os.Getuid() || gid != os.Getgid() {
		t.Fatalf("owner = %d %d %v", uid, gid, ok)
	}
	give(Status{Dir: dir, Files: []File{{Path: f}, {Path: "/etc/passwd"}}}) // a path outside the folder is left alone
	if _, _, ok := owner("/"); ok {
		t.Error("root's folder counts")
	}
}
