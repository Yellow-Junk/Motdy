// Package snapshot stores what "motdy refresh" gathered, so that "motdy show"
// can display slow results without waiting for them.
package snapshot

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Check is the result of one reminder's check command.
type Check struct {
	// Script is the command that ran, so an edited check is not trusted.
	Script string `json:"script"`
	// Detail is what to show for a due reminder; empty means nothing is due.
	Detail string `json:"detail"`
}

// Snapshot is the result of one refresh.
type Snapshot struct {
	Taken   time.Time         `json:"taken"`
	Weekday string            `json:"weekday"`
	Vars    map[string]string `json:"vars"`
	Checks  map[string]Check  `json:"checks"`
}

// Path returns where the snapshot for a configuration file lives.
func Path(dir, configPath string) string {
	sum := sha256.Sum256([]byte(configPath))
	return filepath.Join(dir, fmt.Sprintf("snapshot-%x.json", sum[:6]))
}

// Load reads a snapshot. A missing file is reported as ok == false.
func Load(path string) (s Snapshot, ok bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Snapshot{}, false, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("read snapshot %s: %w", path, err)
	}
	return s, true, nil
}

// Save atomically writes a snapshot readable only by its owner.
func Save(path string, s Snapshot) error {
	// Strings, maps and a time of this era always marshal.
	data, _ := json.Marshal(s)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// CreateTemp makes the file with mode 0600.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".snapshot-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename

	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
