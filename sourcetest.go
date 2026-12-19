package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// testSource checks that a search source answers, before it is saved: a bare Prowlarr address is asked for its
// status, a bare Jackett address or a Torznab address for what it can search. An empty key means the one saved for that source. Admins only.
func (a *App) testSource(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.Admin {
		fail(w, http.StatusForbidden, "Only admins can change search sources")
		return
	}
	var in Source
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	in.URL = strings.TrimSpace(in.URL)
	p, err := url.Parse(in.URL)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
		fail(w, http.StatusBadRequest, "A source address must start with http:// or https://")
		return
	}
	if in.APIKey == "" && in.ID != "" {
		a.store.mu.Lock()
		if j := slices.IndexFunc(a.store.Sources, func(s Source) bool { return s.ID == in.ID }); j >= 0 {
			in.APIKey = a.store.Sources[j].APIKey
		}
		a.store.mu.Unlock()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	err = trySource(ctx, in, p)
	if err != nil {
		reply(w, map[string]any{"ok": false, "error": shortErr(err.Error())})
		return
	}
	reply(w, map[string]any{"ok": true})
}

func trySource(ctx context.Context, src Source, p *url.URL) error {
	kind := ""
	if strings.Trim(p.Path, "/") == "" {
		kindOf.Delete(src.URL) // look again: the address may now be something else
		k, err := managerKind(ctx, src)
		if err != nil {
			return err
		}
		kind = k
	}
	if kind == "jackett" {
		p = p.JoinPath("api/v2.0/indexers/all/results/torznab/api")
	} else if kind != "" {
		var status struct {
			Version string `json:"version"`
		}
		if err := prowlarrCall(ctx, src, http.MethodGet, "/api/v1/system/status", nil, &status); err != nil {
			return err
		}
		if status.Version == "" {
			return errors.New("not a Prowlarr address")
		}
		return nil
	}
	v := p.Query()
	v.Set("t", "caps")
	if src.APIKey != "" {
		v.Set("apikey", src.APIKey)
	}
	q := *p
	q.RawQuery = v.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.String(), nil)
	if err != nil {
		return err
	}
	res, err := searchClient.Do(req)
	if ue := (*url.Error)(nil); errors.As(err, &ue) {
		return ue.Err // without the address, which holds the key
	} else if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return errors.New(res.Status)
	}
	// Torznab answers <caps> when it works and <error description="..."> when it doesn't
	var doc struct {
		XMLName xml.Name
		Desc    string `xml:"description,attr"`
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&doc); err != nil {
		return errors.New("not a Torznab address")
	}
	switch doc.XMLName.Local {
	case "caps":
		return nil
	case "error":
		if doc.Desc != "" {
			return errors.New(doc.Desc)
		}
	}
	return errors.New("not a Torznab address")
}
