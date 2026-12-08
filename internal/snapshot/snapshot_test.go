package snapshot

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func sample() Snapshot {
	return Snapshot{
		Taken:   time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC),
		Weekday: "Tuesday",
		Vars:    map[string]string{"Containers": "2"},
		Checks:  map[string]Check{"updates": {Script: "echo 3", Detail: "3"}},
	}
}

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "snapshot.json")
	if err := Save(path, sample()); err != nil {
		t.Fatal(err)
	}
	got, ok, err := Load(path)
	if err != nil || !ok || !reflect.DeepEqual(got, sample()) {
		t.Errorf("Load = %+v, %v, %v", got, ok, err)
	}
}

// The snapshot holds command output, which may be private.
func TestSaveIsPrivateAndLeavesNoTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snapshot.json")
	for range 2 { // the second save replaces the first
		if err := Save(path, sample()); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v; want 0600", info.Mode(), err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("left %d files behind", len(entries))
	}
}

func TestLoadMissing(t *testing.T) {
	if _, ok, err := Load(filepath.Join(t.TempDir(), "none.json")); ok || err != nil {
		t.Errorf("ok = %v, err = %v; a missing snapshot is not an error", ok, err)
	}
}

func TestLoadBroken(t *testing.T) {
	dir := t.TempDir()
	corrupt := filepath.Join(dir, "corrupt.json")
	if err := os.WriteFile(corrupt, []byte(`{"taken":`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{corrupt, dir} {
		if _, ok, err := Load(path); ok || err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("Load(%s) = %v, %v; want an error naming it", path, ok, err)
		}
	}
}

func TestSaveErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Save(filepath.Join(file, "snapshot.json"), sample()); err == nil {
		t.Error("expected an error below a regular file")
	}
	if err := Save(t.TempDir(), sample()); err == nil {
		t.Error("expected an error when the target is a directory")
	}
}

// Two configurations must not overwrite each other's results.
func TestPathIsPerConfig(t *testing.T) {
	a, b := Path("/state", "/home/u/a.yaml"), Path("/state", "/home/u/b.yaml")
	if a == b || filepath.Dir(a) != "/state" || !strings.HasSuffix(a, ".json") {
		t.Errorf("a = %s, b = %s", a, b)
	}
	if a != Path("/state", "/home/u/a.yaml") {
		t.Error("the path must be stable")
	}
}

func TestSaveInReadOnlyDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := Save(filepath.Join(dir, "snapshot.json"), sample()); err == nil {
		t.Error("expected an error")
	}
}
