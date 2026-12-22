package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Meta is what this app remembers about a download that aria2 doesn't: whose it is and when it finished
type Meta struct {
	Owner string `json:"owner"`
	UID   int    `json:"uid"` // files are given to this owner when done
	GID   int    `json:"gid"`
	Added int64  `json:"added"`
	Done  int64  `json:"done,omitempty"`
	Given bool   `json:"given,omitempty"` // files were given to the owner
	// a scheduled download waits paused until At, then starts; Planned stays, so it is listed with the scheduled ones
	At      int64 `json:"at,omitempty"`
	Planned bool  `json:"planned,omitempty"`
	Held    bool  `json:"held,omitempty"` // paused by this app because it is outside the download hours
	// what it looked like when it ended: aria2 forgets finished downloads when it restarts
	Last *Ended `json:"last,omitempty"`
}

// Ended is a finished or failed download as it was last seen
type Ended struct {
	Status string   `json:"status"` // complete or error
	Name   string   `json:"name"`
	Kind   string   `json:"kind"`
	Total  int64    `json:"total"`
	Dir    string   `json:"dir"`   // in the container
	Files  []string `json:"files"` // in the container
	URIs   []string `json:"uris,omitempty"`
	Error  string   `json:"error,omitempty"`
}

// Source is a Torznab search address, such as one from Jackett or Prowlarr
type Source struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	URL    string `json:"url"`
	APIKey string `json:"apikey,omitempty"`
	// the sign-in this app gave a manager installed beside it, shown to admins so they can open it
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
}

type saved struct {
	Tasks   map[string]*Meta    `json:"tasks"`
	Sources []Source            `json:"sources"`
	Dirs    map[string]string   `json:"dirs"`              // the last folder each user saved to
	Places  map[string][]string `json:"places"`            // every folder each user saved to, until they take it off their list
	Checks  map[string]*Check   `json:"checks"`            // the last check of each public site, by Prowlarr definition name
	Speed   Speed               `json:"speed"`             // how fast and when downloads run
	Bundled map[string]bool     `json:"bundled,omitempty"` // the managers installed beside this app that were added once, by kind
	Picked  map[string]bool     `json:"picked,omitempty"`  // those whose sites to start with were chosen, by kind
	Filter  *Filter             `json:"filter,omitempty"`  // the content filter; nil is the defaults
}

// Store keeps saved in one JSON file, written whole each time
type Store struct {
	file string
	mu   sync.Mutex
	saved
}

func openStore(dir string) (*Store, error) {
	s := &Store{file: filepath.Join(dir, "state.json")}
	b, err := os.ReadFile(s.file)
	if err == nil {
		err = json.Unmarshal(b, &s.saved)
	} else if os.IsNotExist(err) {
		err = nil
	}
	if s.Tasks == nil {
		s.Tasks = map[string]*Meta{}
	}
	if s.Places == nil {
		s.Places = map[string][]string{}
	}
	if s.Dirs == nil {
		s.Dirs = map[string]string{}
	}
	return s, err
}

// write saves the file; call with mu held
func (s *Store) write() error {
	b, err := json.MarshalIndent(s.saved, "", " ")
	if err != nil {
		return err
	}
	tmp := s.file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.file)
}
