// Package state remembers which classics have already been announced, so
// alerts only fire for new ones. It stores film keys and dates only: nothing
// personal, safe to commit to a public repo.
package state

import (
	"encoding/json"
	"errors"
	"os"
	"time"
)

// Seen maps a film key (cinema|title) to when it was first announced.
type Seen struct {
	path    string
	Fresh   bool // no file existed: first run
	entries map[string]time.Time
}

// Load reads the state file, or starts fresh if there isn't one.
func Load(path string) (*Seen, error) {
	s := &Seen{path: path, entries: map[string]time.Time{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		s.Fresh = true
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return s, json.Unmarshal(b, &s.entries)
}

// Has reports whether key was announced before.
func (s *Seen) Has(key string) bool { _, ok := s.entries[key]; return ok }

// Add records key as announced at t.
func (s *Seen) Add(key string, t time.Time) { s.entries[key] = t }

// Prune forgets entries older than maxAge, so a film that returns months
// later is announced again.
func (s *Seen) Prune(now time.Time, maxAge time.Duration) {
	for k, t := range s.entries {
		if now.Sub(t) > maxAge {
			delete(s.entries, k)
		}
	}
}

// Save writes the state file.
func (s *Seen) Save() error {
	b, err := json.MarshalIndent(s.entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, append(b, '\n'), 0o644)
}
