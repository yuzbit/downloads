package main

import "slices"

// kinds sums up what a site has, from the Newznab categories in its Prowlarr definition: "General" for a site with
// most kinds, else up to three in the site's own order. "Anime" stands for TV when the only TV it names is anime.
func kinds(d definition) []string {
	caps, _ := d["capabilities"].(map[string]any)
	cats, _ := caps["categories"].([]any)
	names := map[int]string{1000: "Games", 2000: "Movies", 3000: "Music", 4000: "Software", 5000: "TV", 6000: "Adult", 7000: "Books", 8000: "Other"}
	var tops []int
	tvSubs, anime := 0, false
	for _, c := range cats {
		m, _ := c.(map[string]any)
		id, _ := m["id"].(float64)
		top := int(id) / 1000 * 1000
		if id >= 100000 || names[top] == "" {
			continue
		}
		if !slices.Contains(tops, top) {
			tops = append(tops, top)
		}
		subs, _ := m["subCategories"].([]any)
		for _, s := range subs {
			sm, _ := s.(map[string]any)
			if sid, _ := sm["id"].(float64); int(sid)/1000 == 5 {
				if sid == 5070 {
					anime = true
				} else {
					tvSubs++
				}
			}
		}
	}
	if len(tops) >= 5 {
		return []string{"General"}
	}
	out := []string{}
	for _, top := range tops {
		if top == 8000 && len(tops) > 1 {
			continue // "other" says nothing next to real kinds
		}
		n := names[top]
		if top == 5000 && anime && tvSubs == 0 {
			n = "Anime"
		}
		out = append(out, n)
		if len(out) == 3 {
			break
		}
	}
	return out
}
