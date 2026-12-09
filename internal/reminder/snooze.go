package reminder

import (
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Snooze hides a reminder for a while.
type Snooze struct {
	// Until is when the reminder may be listed again.
	Until time.Time
	// Baseline is what a check printed when it was snoozed. The reminder
	// returns early if the output grows, which is empty for "every" reminders.
	Baseline string
}

// Hides reports whether the reminder stays out of the list. For a watched
// (check) reminder, output that grew or changed brings it back: a number
// larger than the baseline, or any other text that differs. Shrinking numbers
// are progress. An "every" reminder's detail changes daily, so it is not
// compared.
func (sn Snooze) Hides(now time.Time, detail string, watch bool) bool {
	if !now.Before(sn.Until) {
		return false
	}
	if !watch {
		return true
	}
	was, current := strings.TrimSpace(sn.Baseline), strings.TrimSpace(detail)
	if current == "" { // nothing due: nothing to show anyway
		return true
	}
	if a, ok := parseNumber(was); ok {
		if b, ok := parseNumber(current); ok {
			return b.Cmp(a) <= 0
		}
	}
	return was == current
}

// plainNumber is a count or a decimal reading, such as "22" or "2.50".
var plainNumber = regexp.MustCompile(`^[+-]?[0-9]{1,30}(\.[0-9]{1,30})?$`)

// parseNumber reads a plain number exactly, so big counts and decimals compare
// without rounding.
func parseNumber(s string) (*big.Rat, bool) {
	if !plainNumber.MatchString(s) {
		return nil, false
	}
	return new(big.Rat).SetString(s)
}

func (s State) snoozePath(name string) (string, error) {
	if !validName.MatchString(name) {
		return "", fmt.Errorf("invalid reminder name %q: use letters, digits, - and _", name)
	}
	return filepath.Join(s.Dir, ".snooze", name), nil
}

// SetSnooze records a snooze, replacing an earlier one.
func (s State) SetSnooze(name string, sn Snooze) error {
	path, err := s.snoozePath(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(sn.Until.Format(time.RFC3339)+"\n"+sn.Baseline+"\n"), 0o600)
}

// GetSnooze returns a reminder's snooze, or false when it has none.
func (s State) GetSnooze(name string) (Snooze, bool, error) {
	path, err := s.snoozePath(name)
	if err != nil {
		return Snooze{}, false, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Snooze{}, false, nil
	}
	if err != nil {
		return Snooze{}, false, err
	}
	first, rest, _ := strings.Cut(string(data), "\n")
	until, err := time.Parse(time.RFC3339, first)
	if err != nil {
		return Snooze{}, false, fmt.Errorf("snooze record for %q is damaged: %w", name, err)
	}
	return Snooze{Until: until, Baseline: strings.TrimSuffix(rest, "\n")}, true, nil
}

// ClearSnooze removes a snooze. Having none is fine.
func (s State) ClearSnooze(name string) error {
	path, err := s.snoozePath(name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
