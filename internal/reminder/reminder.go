// Package reminder parses reminder intervals and records when interval
// reminders were last done.
package reminder

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Item is a reminder that needs attention, as seen by templates.
type Item struct {
	Name string
	// Text describes what to do.
	Text string
	// Command is a hint for how to do it. motdy never runs it.
	Command string
	// Detail says why it is listed, e.g. "never done" or a check's output.
	Detail string
}

const day = 24 * time.Hour

// ParseInterval parses an "every" value: whole days ("14d"), weeks ("2w") or
// any Go duration ("36h"). It must be positive.
func ParseInterval(value string) (time.Duration, error) {
	invalid := fmt.Errorf("invalid interval %q: use e.g. \"14d\", \"2w\" or \"36h\"", value)

	for suffix, unit := range map[string]time.Duration{"d": day, "w": 7 * day} {
		number, ok := strings.CutSuffix(value, suffix)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(number)
		if err != nil || n <= 0 || int64(n) > math.MaxInt64/int64(unit) {
			return 0, invalid
		}
		return time.Duration(n) * unit, nil
	}

	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return 0, invalid
	}
	return d, nil
}

// State records when interval reminders were last done: one empty file per
// reminder in Dir, whose modification time is the moment it was done.
type State struct{ Dir string }

// validName keeps reminder names usable as file names.
var validName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ValidName reports whether name can be used for a reminder's records.
func ValidName(name string) bool { return validName.MatchString(name) }

func (s State) path(name string) (string, error) {
	if !validName.MatchString(name) {
		return "", fmt.Errorf("invalid reminder name %q: use letters, digits, - and _", name)
	}
	return filepath.Join(s.Dir, name), nil
}

// MarkDone records that name was done at now.
func (s State) MarkDone(name string, now time.Time) error {
	path, err := s.path(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Chtimes(path, now, now)
}

// LastDone returns when name was last done, or false if never.
func (s State) LastDone(name string) (time.Time, bool, error) {
	path, err := s.path(name)
	if err != nil {
		return time.Time{}, false, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return info.ModTime(), true, nil
}
