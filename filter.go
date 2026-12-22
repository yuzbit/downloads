package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Content filter: an admin can hide adult content and violent or gory content from search results, and any title with
// words they list. It applies to everyone. Adult results are known by the adult category the site gives them and
// by words in the title; violent ones by words only, as sites have no category for them.

// Filter is the content filter as saved; nil means the defaults, with both kinds hidden
type Filter struct {
	Adult    bool     `json:"adult"`
	Violence bool     `json:"violence"`
	Words    []string `json:"words"`
}

var defaultFilter = Filter{Adult: true, Violence: true, Words: []string{}}

// Words in Latin letters count only as whole words, so "porn" doesn't hide "Pornography Act" but "sex" isn't listed
// at all, as it is in too many ordinary titles; words in Chinese or Japanese count anywhere in the title.
var (
	adultWords = []string{
		"xxx", "porn", "porno", "pornhub", "hentai", "jav", "milf", "onlyfans", "brazzers", "bangbros", "nsfw", "erotic",
		"erotica", "uncensored", "fc2-ppv", "fc2ppv",
		"成人", "色情", "情色", "无码", "無碼", "有码", "有碼", "里番", "裏番", "三级片", "三級片", "黄片", "黃片", "av女优", "av女優",
		"エロ", "アダルト", "無修正",
	}
	violentWords = []string{
		"gore", "snuff", "beheading", "beheaded", "guro", "torture porn",
		"血腥", "斩首", "斬首", "虐杀", "虐殺", "猎奇", "獵奇", "重口", "グロ",
	}
)

// filter returns the saved filter, or the defaults
func (a *App) filter() Filter {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	if a.store.Filter == nil {
		return defaultFilter
	}
	return *a.store.Filter
}

// matcher is the filter made ready to test titles
type matcher struct {
	adult bool
	latin *regexp.Regexp // whole words
	cjk   []string       // anywhere
}

func (f Filter) matcher() matcher {
	var words []string
	if f.Adult {
		words = append(words, adultWords...)
	}
	if f.Violence {
		words = append(words, violentWords...)
	}
	words = append(words, f.Words...)
	m := matcher{adult: f.Adult}
	var latin []string
	for _, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		if w == "" {
			continue
		}
		if strings.IndexFunc(w, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
			m.cjk = append(m.cjk, w)
		} else {
			latin = append(latin, regexp.QuoteMeta(w))
		}
	}
	if len(latin) > 0 {
		// a word is set apart by anything but a letter or digit, so "jav" hides "[JAV]" and "JAV-123" but not "java"
		m.latin = regexp.MustCompile(`(?i)(^|[^\pL\pN])(` + strings.Join(latin, "|") + `)($|[^\pL\pN])`)
	}
	return m
}

// hides says a result is left out
func (m matcher) hides(h Hit) bool {
	if m.adult && slices.ContainsFunc(h.Cats, func(c int) bool { return c >= 6000 && c < 7000 }) {
		return true
	}
	t := strings.ToLower(h.Name)
	if m.latin != nil && m.latin.MatchString(t) {
		return true
	}
	return slices.ContainsFunc(m.cjk, func(w string) bool { return strings.Contains(t, w) })
}

// keep drops the hidden results and says how many there were
func (m matcher) keep(hits []Hit) ([]Hit, int) {
	n := len(hits)
	hits = slices.DeleteFunc(hits, m.hides)
	return hits, n - len(hits)
}

// adultOnly says a site has nothing but adult content, so it isn't turned on while adult content is hidden
func adultOnly(s Site) bool {
	return len(s.Kinds) == 1 && s.Kinds[0] == "Adult"
}

func (a *App) getFilter(w http.ResponseWriter, r *http.Request, u *User) {
	reply(w, a.filter())
}

// saveFilter keeps the content filter. Admins only.
func (a *App) saveFilter(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.Admin {
		fail(w, http.StatusForbidden, "Only admins can change the content filter")
		return
	}
	var in Filter
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	words := []string{}
	for _, w := range in.Words {
		w = strings.TrimSpace(w)
		if w != "" && len(w) <= 64 && !slices.Contains(words, w) && len(words) < 500 {
			words = append(words, w)
		}
	}
	in.Words = words
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	a.store.Filter = &in
	if err := a.store.write(); err != nil {
		fail(w, http.StatusInternalServerError, "Can't save")
		return
	}
	reply(w, map[string]bool{"ok": true})
}
