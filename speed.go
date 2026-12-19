package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// Speed is how fast downloads may go and when, for every download on this machine. Admins only.
//   - Mode "full" downloads at full speed; "net" keeps to Down and Up, leaving room for browsing.
//   - Hours: downloads only run from From to To (local time, "HH:MM", past midnight allowed);
//     outside those hours the ones running are paused and start again when the hours come round.
type Speed struct {
	Mode  string `json:"mode"`
	Down  int64  `json:"down"` // KB/s, 0 is no limit
	Up    int64  `json:"up"`   // KB/s, 0 is no limit
	Hours bool   `json:"hours"`
	From  string `json:"from"`
	To    string `json:"to"`
}

func (s Speed) clean() Speed {
	if s.Mode != "net" {
		s.Mode = "full"
	}
	if s.From == "" {
		s.From = "01:00"
	}
	if s.To == "" {
		s.To = "07:00"
	}
	return s
}

// clock turns "HH:MM" into minutes after midnight
func clock(v string) (int, bool) {
	t, err := time.Parse("15:04", v)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// open says whether downloads may run at now
func (s Speed) open(now time.Time) bool {
	if !s.Hours {
		return true
	}
	from, ok1 := clock(s.From)
	to, ok2 := clock(s.To)
	if !ok1 || !ok2 || from == to {
		return true
	}
	m := now.Hour()*60 + now.Minute()
	if from < to {
		return m >= from && m < to
	}
	return m >= from || m < to // the hours run past midnight
}

func (a *App) speed(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.Admin {
		fail(w, http.StatusForbidden, "Only admins can change download settings")
		return
	}
	a.store.mu.Lock()
	s := a.store.Speed.clean()
	a.store.mu.Unlock()
	reply(w, s)
}

func (a *App) saveSpeed(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.Admin {
		fail(w, http.StatusForbidden, "Only admins can change download settings")
		return
	}
	var in Speed
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, "Bad settings")
		return
	}
	in = in.clean()
	if in.Down < 0 || in.Up < 0 {
		fail(w, http.StatusBadRequest, "A speed can't be below zero")
		return
	}
	if _, ok := clock(in.From); !ok {
		fail(w, http.StatusBadRequest, "Bad start time")
		return
	}
	if _, ok := clock(in.To); !ok {
		fail(w, http.StatusBadRequest, "Bad end time")
		return
	}
	a.store.mu.Lock()
	a.store.Speed = in
	err := a.store.write()
	a.store.mu.Unlock()
	if err != nil {
		fail(w, http.StatusInternalServerError, "Couldn't save the settings")
		return
	}
	if err := a.limit(r.Context(), in); err != nil {
		fail(w, http.StatusBadGateway, "The download engine didn't take the new speed")
		return
	}
	reply(w, in)
}

// limit tells aria2 the speeds to keep to
func (a *App) limit(ctx context.Context, s Speed) error {
	kb := func(v int64) string {
		if s.Mode != "net" || v <= 0 {
			return "0"
		}
		return fmt.Sprintf("%dK", v)
	}
	_, err := a.aria.call(ctx, "aria2.changeGlobalOption", map[string]string{
		"max-overall-download-limit": kb(s.Down),
		"max-overall-upload-limit":   kb(s.Up),
	})
	return err
}

// keepHours pauses downloads that run outside the download hours and starts them again when the hours come.
// Called from watch with the store locked; says whether it changed anything to save.
func (a *App) keepHours(ctx context.Context, all []Status, now time.Time) bool {
	open := a.store.Speed.open(now)
	changed := false
	for _, s := range all {
		m := a.store.Tasks[s.GID]
		if m == nil || len(s.FollowedBy) > 0 {
			continue
		}
		running := (s.Status == "active" && s.Seeder != "true") || s.Status == "waiting"
		switch {
		case !open && running && m.At == 0:
			if _, err := a.aria.call(ctx, "aria2.forcePause", s.GID); err == nil && !m.Held {
				m.Held, changed = true, true
			}
		case open && m.Held:
			if s.Status == "paused" {
				_, _ = a.aria.call(ctx, "aria2.unpause", s.GID)
			}
			m.Held, changed = false, true
		}
	}
	return changed
}

// startSpeed applies the saved speeds once aria2 is up
func (a *App) startSpeed(ctx context.Context) {
	a.store.mu.Lock()
	s := a.store.Speed.clean()
	a.store.mu.Unlock()
	if err := a.limit(ctx, s); err != nil {
		slog.Error("setting speed", "err", err)
	}
}
