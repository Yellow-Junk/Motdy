package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Forget deletes what motdy has saved for a configuration: the refresh results
// and the render cache. With all, the "done" records too. Other files in those
// directories are left alone.
func Forget(o Options, all bool) error {
	o.withDefaults()
	path, err := o.snapshotPath()
	if err != nil {
		return err
	}
	// snapshotPath succeeded, so the marker resolves too.
	marker, _ := o.liveMarker()
	files := []string{path, marker}
	if cache, err := os.UserCacheDir(); err == nil {
		files = append(files, filepath.Join(cache, "motdy", "motd"), filepath.Join(cache, "motdy", "motd.nocolor"))
	}

	var errs []error
	for _, file := range files {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if all {
		learned, err := o.knownTipsPath()
		if err == nil {
			err = os.Remove(learned)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
		state, err := o.state()
		if err == nil {
			err = os.RemoveAll(state.Dir)
		}
		errs = append(errs, err)
	}
	// Removing a directory only works once it is empty, which is the point.
	for _, file := range files {
		_ = os.Remove(filepath.Dir(file))
	}
	return errors.Join(errs...)
}
