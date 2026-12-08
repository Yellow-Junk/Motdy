// Package paths provides shared filesystem path helpers.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Expand expands environment variables and a leading "~" to the user's
// home directory.
func Expand(path string) (string, error) {
	path = os.ExpandEnv(path)

	if path == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("expand %q: %w", path, err)
		}
		return home, nil
	}

	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~"+string(filepath.Separator)) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("expand %q: %w", path, err)
		}
		return filepath.Join(home, path[2:]), nil
	}

	return path, nil
}
