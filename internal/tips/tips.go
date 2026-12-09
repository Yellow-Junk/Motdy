// Package tips picks the tip of the day from the user's cheat sheet and keeps
// track of the ones they have learned.
package tips

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motdy/internal/config"
)

// ID names a tip by its text, so editing the command or reordering the list
// keeps it known.
func ID(tip config.Tip) string {
	sum := sha256.Sum256([]byte(tip.Text))
	return hex.EncodeToString(sum[:4])
}

// Pick returns today's tip, or nil when there is none to show. It depends only
// on the date, so every shell agrees. A learned tip is skipped by moving on to
// the next, so retiring one does not reshuffle the others.
func Pick(all []config.Tip, known map[string]bool, now time.Time) *config.Tip {
	year, month, day := now.Date()
	start := int(time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Unix() / 86400 % int64(max(len(all), 1)))
	for i := range all {
		tip := all[(start+i)%len(all)]
		if !known[ID(tip)] {
			return &tip
		}
	}
	return nil
}

// Line is a tip on one line, for templates that have room for a quote.
func Line(tip *config.Tip) string {
	switch {
	case tip == nil:
		return ""
	case tip.Command == "":
		return tip.Text
	}
	return tip.Text + ": " + tip.Command
}

// Fit shortens words longer than width to fit, ending them with an ellipsis.
// Wrapping breaks lines at spaces, so a long URL or path would overflow.
func Fit(s string, width int) string {
	words := strings.Split(s, " ")
	for i, word := range words {
		if runes := []rune(word); len(runes) > width {
			words[i] = string(runes[:width-1]) + "…"
		}
	}
	return strings.Join(words, " ")
}

// Store remembers which tips the user has learned.
type Store struct{ Path string }

// Load returns the ids of the learned tips.
func (s Store) Load() (map[string]bool, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		if id := strings.TrimSpace(line); id != "" {
			known[id] = true
		}
	}
	return known, nil
}

// Retire records that a tip is learned.
func (s Store) Retire(id string) error {
	known, err := s.Load()
	if err != nil || known[id] {
		return err
	}
	data, _ := os.ReadFile(s.Path)
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.Path, append(data, id+"\n"...), 0o600)
}
