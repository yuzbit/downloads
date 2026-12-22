package main

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// Sites to start with: a manager installed beside this app comes with no sites, so nothing could be searched. Once
// its search sources are added, the public sites of each are checked and every one that answers is turned on, a
// site both managers have only once, in the one where it answered faster. It is done once: an admin changes them in Sites.

// pickSites turns on sites in the bundled managers that have none yet
func (a *App) pickSites(ctx context.Context) {
	a.store.mu.Lock()
	var kinds []string
	for k, done := range a.store.Bundled {
		if done && !a.store.Picked[k] {
			kinds = append(kinds, k)
		}
	}
	a.store.mu.Unlock()
	if len(kinds) == 0 {
		return
	}
	var ms []manager
	for _, m := range a.managers(ctx) {
		if slices.Contains(kinds, m.Kind) && a.bundledURL(m.URL) {
			ms = append(ms, m)
		}
	}
	type found struct {
		m    manager
		site Site
		ms   int64
	}
	var all []found
	var empty []manager
	noAdult := a.filter().Adult
	for _, m := range ms {
		of := m.sitesOf()
		list, err := of.sites(ctx)
		if err != nil {
			slog.Warn("sites to start with", "kind", m.Kind, "err", err)
			continue
		}
		if slices.ContainsFunc(list, func(s Site) bool { return s.On }) {
			a.donePicking(m.Kind) // chosen already, by hand
			continue
		}
		if err := a.runChecks(ctx, m); err != nil {
			slog.Warn("sites to start with", "kind", m.Kind, "err", err)
			continue
		}
		empty = append(empty, m)
		a.store.mu.Lock()
		for _, s := range list {
			if c := a.store.Checks[of.key(s.ID)]; c != nil && c.OK && !(noAdult && adultOnly(s)) {
				all = append(all, found{m, s, c.MS})
			}
		}
		a.store.mu.Unlock()
	}
	slices.SortFunc(all, func(x, y found) int { return int(x.ms - y.ms) })
	on := map[string][]string{} // by manager id
	var names []string
	for _, f := range all {
		name := strings.ToLower(f.site.Name)
		if slices.Contains(names, name) {
			continue
		}
		names = append(names, name)
		on[f.m.ID] = append(on[f.m.ID], f.site.ID)
	}
	for _, m := range empty {
		if len(on[m.ID]) == 0 {
			a.donePicking(m.Kind) // none answered or all are in the other manager; Sites shows the checks
			continue
		}
		failed, err := m.sitesOf().save(ctx, on[m.ID])
		if err != nil {
			slog.Warn("sites to start with", "kind", m.Kind, "err", err)
			continue
		}
		slog.Info("turned on sites to start with", "kind", m.Kind, "sites", len(on[m.ID])-len(failed))
		a.donePicking(m.Kind)
	}
}

// bundledURL says the address is one of a manager installed beside this app
func (a *App) bundledURL(u string) bool {
	return slices.ContainsFunc(bundledFrom(), func(b bundled) bool { return strings.TrimRight(b.URL, "/") == strings.TrimRight(u, "/") })
}

func (a *App) donePicking(kind string) {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	if a.store.Picked == nil {
		a.store.Picked = map[string]bool{}
	}
	a.store.Picked[kind] = true
	_ = a.store.write()
}

// runChecks checks every public site of a manager and waits for it, showing its progress in Sites like a check started there
func (a *App) runChecks(ctx context.Context, m manager) error {
	a.startChecks(m)
	for {
		a.checks.mu.Lock()
		busy := a.checks.runs[m.ID] != nil
		a.checks.mu.Unlock()
		if !busy {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}
