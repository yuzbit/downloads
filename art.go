package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode"
)

// Pictures for search results, so it's clear what a result is when its name doesn't say. A result keeps the
// picture its site gives; one with an IMDb number gets that film's poster; the others get the cover of the
// Bangumi (bgm.tv) entry their name matches, which covers Chinese and Japanese films, shows and anime well.

// bangumiURL is Bangumi's search; tests point it elsewhere
var bangumiURL = "https://api.bgm.tv/v0/search/subjects?limit=10"

// subject is one Bangumi entry: its names and its cover
type subject struct {
	Names []string
	Cover string
}

// bangumi looks q up on Bangumi, keeping anime (2) and films and shows (6) that have a cover. It gives nothing
// when Bangumi doesn't answer: the results just go without pictures.
func bangumi(ctx context.Context, q string) []subject {
	body, _ := json.Marshal(map[string]any{"keyword": q, "filter": map[string]any{"type": []int{2, 6}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, bangumiURL, bytes.NewReader(body))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "yesnas-downloads (https://github.com/yuzbit/yesnas)") // Bangumi asks clients to say who they are
	res, err := searchClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var out struct {
		Data []struct {
			Name   string `json:"name"`
			NameCN string `json:"name_cn"`
			Images struct {
				Small string `json:"small"`
			} `json:"images"`
		} `json:"data"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&out) != nil {
		return nil
	}
	var subs []subject
	for _, d := range out.Data {
		if d.Images.Small == "" {
			continue
		}
		s := subject{Cover: d.Images.Small}
		for _, n := range []string{d.NameCN, d.Name} {
			if n = strings.TrimSpace(n); n != "" {
				s.Names = append(s.Names, n)
			}
		}
		subs = append(subs, s)
	}
	return subs
}

// imdbPoster is the poster of the film with IMDb number id
func imdbPoster(id int) string {
	return fmt.Sprintf("https://images.metahub.space/poster/small/tt%07d/img", id)
}

// withArt gives each result that has no picture the cover of the Bangumi entry whose name is in its own name, the
// longest such name winning (流浪地球2 over 流浪地球). A result that matches no entry gets the cover of the entry
// named most nearly q, since it is about q: the cover then shows what was searched for. Bangumi is asked only
// for searches in Chinese or Japanese: for others it finds look-alike names, such as a game for a film.
func withArt(hits []Hit, subs []subject, q string) []Hit {
	if len(subs) == 0 || !wide(q) {
		return hits
	}
	fallback, near := "", 0
	for _, s := range subs {
		for _, n := range s.Names {
			if has(strings.ToLower(n), q) && (fallback == "" || len([]rune(n)) < near) {
				fallback, near = s.Cover, len([]rune(n))
			}
		}
	}
	for i := range hits {
		if hits[i].Poster != "" {
			continue
		}
		title, best, cover := strings.ToLower(hits[i].Name), 0, fallback
		for _, s := range subs {
			for _, n := range s.Names {
				if len([]rune(n)) > best && has(title, n) {
					best, cover = len([]rune(n)), s.Cover
				}
			}
		}
		hits[i].Poster = cover
	}
	return hits
}

// has says whether title has every word of q as it is
func has(title, q string) bool {
	words := strings.Fields(strings.ToLower(q))
	return len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(title, w) })
}

// wide says whether q has Chinese or Japanese in it
func wide(q string) bool {
	return strings.ContainsFunc(q, func(r rune) bool {
		return unicode.Is(unicode.Han, r) || unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
	})
}
