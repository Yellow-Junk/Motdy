package sysinfo

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// override points a package variable at a test value for one test.
func override[T any](t *testing.T, target *T, value T) {
	t.Helper()
	old := *target
	*target = value
	t.Cleanup(func() { *target = old })
}

func fixture(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func expect(t *testing.T, name, want string) {
	t.Helper()
	got, err := Variables[name].Provider()
	if err != nil || got != want {
		t.Errorf("%s = %q, %v; want %q", name, got, err, want)
	}
}

func expectError(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if got, err := Variables[name].Provider(); err == nil {
			t.Errorf("%s = %q; want an error", name, got)
		}
	}
}

var (
	uptimeVars = []string{"Uptime", "UptimeSeconds", "BootTime"}
	loadVars   = []string{"LoadAvg", "Load1", "Load5", "Load15"}
	memoryVars = []string{"MemoryUsage", "MemoryPercent", "MemoryTotal", "MemoryUsed"}
	diskVars   = []string{"DiskUsage", "DiskPercent", "DiskTotal", "DiskUsed"}
)

func TestFileBackedProviders(t *testing.T) {
	override(t, &procUptimePath, fixture(t, "90061.5 100.0\n"))
	override(t, &procLoadavgPath, fixture(t, "0.15 0.10 0.08 1/200 123\n"))
	override(t, &procMeminfoPath, fixture(t, meminfoFixture))
	override(t, &procCPUInfoPath, fixture(t, "model name\t: Test CPU\n"))
	override(t, &osReleasePaths, []string{"/nonexistent", fixture(t, osReleaseFixture)})
	override(t, &resolvConfPath, fixture(t, resolvConfFixture))
	override(t, &utmpPaths, []string{"/nonexistent", fixture(t, string(utmpRecord(utmpUserProcess, "u")))})

	proc := t.TempDir()
	for _, dir := range []string{"1", "42", "self"} {
		if err := os.Mkdir(filepath.Join(proc, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(proc, "7"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	override(t, &procDirPath, proc)

	for name, want := range map[string]string{
		"Uptime":        "1 day, 1 hour, 1 minute",
		"UptimeSeconds": "90061",
		"LoadAvg":       "0.15 0.10 0.08",
		"Load1":         "0.15",
		"Load5":         "0.10",
		"Load15":        "0.08",
		"MemoryUsage":   "25.00% (4.00GB / 16.00GB)",
		"MemoryPercent": "25.00%",
		"MemoryTotal":   "16.00GB",
		"MemoryUsed":    "4.00GB",
		"SwapUsage":     "50.00% (1.00GB / 2.00GB)",
		"CPUModel":      "Test CPU",
		"DistroID":      "fedora",
		"OSRelease":     "Fedora Linux 42 (Workstation Edition)",
		"Nameservers":   "192.168.1.1, fd00::1",
		"LoggedInUsers": "1",
		"Processes":     "2",
	} {
		expect(t, name, want)
	}
	if got, err := bootTime(); err != nil || len(got) != len("2006-01-02 15:04:05") {
		t.Errorf("BootTime = %q, %v", got, err)
	}
}

func TestProvidersWithMissingFiles(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, p := range []*string{&procUptimePath, &procLoadavgPath, &procMeminfoPath, &procCPUInfoPath, &procDirPath, &resolvConfPath, &rootMountPoint} {
		override(t, p, missing)
	}
	override(t, &osReleasePaths, []string{missing})
	override(t, &utmpPaths, []string{missing})

	expectError(t, slices.Concat(uptimeVars, loadVars, memoryVars, diskVars,
		[]string{"SwapUsage", "CPUModel", "Processes", "Nameservers", "OSRelease", "DistroID", "LoggedInUsers"})...)
}

func TestProvidersWithMalformedFiles(t *testing.T) {
	empty := fixture(t, "")
	for _, p := range []*string{&procUptimePath, &procLoadavgPath, &procCPUInfoPath, &resolvConfPath} {
		override(t, p, empty)
	}
	override(t, &osReleasePaths, []string{empty})
	override(t, &procMeminfoPath, fixture(t, "MemTotal: 1 kB\nMemAvailable: 2 kB\nBad: x kB\n"))

	expectError(t, slices.Concat(uptimeVars, loadVars, memoryVars,
		[]string{"CPUModel", "Nameservers", "DistroID"})...)
	expect(t, "SwapUsage", "disabled")

	override(t, &procUptimePath, fixture(t, "soon\n"))
	expectError(t, "Uptime")

	// Kernels without MemAvailable fall back to MemFree.
	override(t, &procMeminfoPath, fixture(t, "MemTotal: 100 kB\nMemFree: 75 kB\n"))
	expect(t, "MemoryPercent", "25.00%")
}

// TestEveryProviderRuns exercises the whole registry against this machine.
// Hosts differ, so only the absence of panics and empty successes is checked.
func TestEveryProviderRuns(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("203.0.113.7\n"))
	}))
	defer server.Close()
	t.Setenv("MOTDY_PUBLIC_IP_URL", server.URL)

	for _, name := range Names() {
		v := Variables[name]
		if v.Description == "" {
			t.Errorf("%s has no description", name)
		}
		if got, err := v.Provider(); err == nil && got == "" {
			t.Errorf("%s returned an empty value without an error", name)
		}
	}
	if !slices.IsSorted(Names()) {
		t.Error("Names() is not sorted")
	}
}

func TestEnvironmentProviders(t *testing.T) {
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("HOME", "/home/u")
	expect(t, "Shell", "/bin/zsh")
	expect(t, "HomeDir", "/home/u")
	t.Setenv("SHELL", "")
	expectError(t, "Shell")

	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_CLIENT", "198.51.100.2 5000 22")
	expect(t, "SSHClient", "198.51.100.2")
	t.Setenv("SSH_CONNECTION", "198.51.100.1 5000 10.0.0.1 22")
	expect(t, "SSHClient", "198.51.100.1")
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_CLIENT", "")
	expectError(t, "SSHClient")

	if _, err := strconv.Atoi(mustValue(t, "CPUCores")); err != nil {
		t.Error("CPUCores is not a number")
	}
}

func mustValue(t *testing.T, name string) string {
	t.Helper()
	value, err := Variables[name].Provider()
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return value
}

func TestPublicIP(t *testing.T) {
	t.Setenv("MOTDY_PUBLIC_IP_URL", "")
	if !strings.HasPrefix(publicIPEndpoint(), "https://") {
		t.Errorf("default endpoint is not HTTPS: %s", publicIPEndpoint())
	}

	status, body := http.StatusOK, "2001:db8::1\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if body == "truncate" {
			w.Header().Set("Content-Length", "50")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	t.Setenv("MOTDY_PUBLIC_IP_URL", server.URL)

	expect(t, "PublicIp", "2001:db8::1")
	body = "<html>\x1b[2Jlog in</html>"
	expectError(t, "PublicIp")
	body = "truncate"
	expectError(t, "PublicIp")
	status = http.StatusBadGateway
	expectError(t, "PublicIp")
	t.Setenv("MOTDY_PUBLIC_IP_URL", "http://127.0.0.1:1")
	expectError(t, "PublicIp")
}

func TestUtmpRecordSize(t *testing.T) {
	for arch, want := range map[string]int{"amd64": 384, "arm64": 400} {
		if got := utmpRecordSize(arch); got != want {
			t.Errorf("utmpRecordSize(%s) = %d; want %d", arch, got, want)
		}
	}
}
