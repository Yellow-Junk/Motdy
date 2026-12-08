package sysinfo

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"os/user"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Paths of proc/sys files read by the providers. Declared as variables so
// tests can point them at fixtures.
var (
	procUptimePath  = "/proc/uptime"
	procLoadavgPath = "/proc/loadavg"
	procMeminfoPath = "/proc/meminfo"
	procCPUInfoPath = "/proc/cpuinfo"
	procDirPath     = "/proc"
	osReleasePaths  = []string{"/etc/os-release", "/usr/lib/os-release"}
	utmpPaths       = []string{"/var/run/utmp", "/run/utmp"}
	resolvConfPath  = "/etc/resolv.conf"
	rootMountPoint  = "/"
)

func hostname() (string, error) {
	return os.Hostname()
}

func userName() (string, error) {
	u, err := user.Current()
	if err == nil && u.Username != "" {
		return u.Username, nil
	}
	if env := os.Getenv("USER"); env != "" {
		return env, nil
	}
	if err != nil {
		return "", err
	}
	return "", errors.New("unable to determine current user")
}

func homeDir() (string, error) {
	return os.UserHomeDir()
}

func shell() (string, error) {
	if s := os.Getenv("SHELL"); s != "" {
		return s, nil
	}
	return "", errors.New("$SHELL is not set")
}

func kernel() (string, error) {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		return "", fmt.Errorf("uname: %w", err)
	}
	return nullString(u.Release[:]), nil
}

func arch() (string, error) {
	return runtime.GOARCH, nil
}

// os-release ------------------------------------------------------------

// parseOSRelease extracts the value of key from os-release formatted data.
func parseOSRelease(data []byte, key string) (string, bool) {
	prefix := key + "="
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) || strings.HasPrefix(line, "#") {
			continue
		}
		value := strings.TrimSpace(line[len(prefix):])
		value = strings.Trim(value, `"'`)
		return value, true
	}
	return "", false
}

func osReleaseField(key string) (string, error) {
	var lastErr error
	for _, path := range osReleasePaths {
		data, err := os.ReadFile(path)
		if err != nil {
			lastErr = err
			continue
		}
		if value, ok := parseOSRelease(data, key); ok {
			return value, nil
		}
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", fmt.Errorf("%s not found in os-release", key)
}

func osRelease() (string, error) {
	return osReleaseField("PRETTY_NAME")
}

func distroID() (string, error) {
	return osReleaseField("ID")
}

// Date & time -----------------------------------------------------------

func currentDate() (string, error) {
	return time.Now().Format("Monday, January 02, 2006"), nil
}

func currentTime() (string, error) {
	return time.Now().Format("15:04:05 MST"), nil
}

func weekday() (string, error) {
	return time.Now().Weekday().String(), nil
}

func timezone() (string, error) {
	name, _ := time.Now().Zone()
	return name, nil
}

// Uptime ----------------------------------------------------------------

func uptimeDuration() (time.Duration, error) {
	data, err := os.ReadFile(procUptimePath)
	if err != nil {
		return 0, err
	}

	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, errors.New("unexpected /proc/uptime contents")
	}

	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, fmt.Errorf("parse uptime: %w", err)
	}
	return time.Duration(seconds * float64(time.Second)), nil
}

func uptime() (string, error) {
	d, err := uptimeDuration()
	if err != nil {
		return "", err
	}
	return formatUptime(d), nil
}

func uptimeSeconds() (string, error) {
	d, err := uptimeDuration()
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(int64(d.Seconds()), 10), nil
}

func bootTime() (string, error) {
	d, err := uptimeDuration()
	if err != nil {
		return "", err
	}
	return time.Now().Add(-d).Format("2006-01-02 15:04:05"), nil
}

// Load average ----------------------------------------------------------

func loadFields() ([]string, error) {
	data, err := os.ReadFile(procLoadavgPath)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return nil, errors.New("unexpected /proc/loadavg contents")
	}
	return fields[:3], nil
}

func loadAvg() (string, error) {
	fields, err := loadFields()
	if err != nil {
		return "", err
	}
	return strings.Join(fields, " "), nil
}

func loadField(i int) func() (string, error) {
	return func() (string, error) {
		fields, err := loadFields()
		if err != nil {
			return "", err
		}
		return fields[i], nil
	}
}

var (
	load1  = loadField(0)
	load5  = loadField(1)
	load15 = loadField(2)
)

// Processes -------------------------------------------------------------

func processes() (string, error) {
	entries, err := os.ReadDir(procDirPath)
	if err != nil {
		return "", err
	}

	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := strconv.Atoi(entry.Name()); err == nil {
			count++
		}
	}
	return strconv.Itoa(count), nil
}

// CPU -------------------------------------------------------------------

func cpuCores() (string, error) {
	return strconv.Itoa(runtime.NumCPU()), nil
}

// parseCPUModel extracts a CPU model name from /proc/cpuinfo contents.
func parseCPUModel(data []byte) string {
	for _, key := range []string{"model name", "Processor", "Hardware"} {
		prefix := key + "\t: "
		for _, line := range strings.Split(string(data), "\n") {
			if rest, ok := strings.CutPrefix(line, prefix); ok {
				return strings.TrimSpace(rest)
			}
		}
	}
	return ""
}

func cpuModel() (string, error) {
	data, err := os.ReadFile(procCPUInfoPath)
	if err != nil {
		return "", err
	}
	if model := parseCPUModel(data); model != "" {
		return model, nil
	}
	return "", errors.New("no CPU model found in cpuinfo")
}

// Memory ----------------------------------------------------------------

// parseMeminfo converts /proc/meminfo contents into a map of kibibyte counts.
func parseMeminfo(data []byte) map[string]uint64 {
	values := make(map[string]uint64)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		value, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		values[key] = value
	}
	return values
}

func meminfo() (map[string]uint64, error) {
	data, err := os.ReadFile(procMeminfoPath)
	if err != nil {
		return nil, err
	}
	return parseMeminfo(data), nil
}

func memoryStats() (total, used uint64, err error) {
	info, err := meminfo()
	if err != nil {
		return 0, 0, err
	}
	total = info["MemTotal"]
	available, ok := info["MemAvailable"]
	if !ok {
		available = info["MemFree"]
	}
	if total < available {
		return 0, 0, errors.New("unexpected meminfo: available exceeds total")
	}
	return total, total - available, nil
}

func memoryUsage() (string, error) {
	total, used, err := memoryStats()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s (%s / %s)", percent(used, total), gibibytes(used), gibibytes(total)), nil
}

func memoryPercent() (string, error) {
	total, used, err := memoryStats()
	if err != nil {
		return "", err
	}
	return percent(used, total), nil
}

func memoryTotal() (string, error) {
	total, _, err := memoryStats()
	if err != nil {
		return "", err
	}
	return gibibytes(total), nil
}

func memoryUsed() (string, error) {
	_, used, err := memoryStats()
	if err != nil {
		return "", err
	}
	return gibibytes(used), nil
}

func swapUsage() (string, error) {
	info, err := meminfo()
	if err != nil {
		return "", err
	}
	total := info["SwapTotal"]
	free := info["SwapFree"]
	if total == 0 {
		return "disabled", nil
	}
	used := total - free
	return fmt.Sprintf("%s (%s / %s)", percent(used, total), gibibytes(used), gibibytes(total)), nil
}

// Disk ------------------------------------------------------------------

func diskStats() (total, used, pct uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(rootMountPoint, &st); err != nil {
		return 0, 0, 0, fmt.Errorf("statfs %s: %w", rootMountPoint, err)
	}

	bsize := uint64(st.Bsize) //nolint:gosec // Bsize is positive on Linux
	total = st.Blocks * bsize
	avail := st.Bavail * bsize
	used = (st.Blocks - st.Bfree) * bsize
	if used+avail > 0 {
		pct = uint64(math.Ceil(float64(used) * 100 / float64(used+avail)))
	}
	return total, used, pct, nil
}

func diskUsage() (string, error) {
	total, used, pct, err := diskStats()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s / %s (%d%%)", humanizeBytes(used), humanizeBytes(total), pct), nil
}

func diskPercent() (string, error) {
	_, _, pct, err := diskStats()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d%%", pct), nil
}

func diskTotal() (string, error) {
	total, _, _, err := diskStats()
	if err != nil {
		return "", err
	}
	return humanizeBytes(total), nil
}

func diskUsed() (string, error) {
	_, used, _, err := diskStats()
	if err != nil {
		return "", err
	}
	return humanizeBytes(used), nil
}

// Logged-in users (utmp) --------------------------------------------------

// utmp record layout (glibc, native endianness). The record size differs per
// architecture; the fields read here sit at the same offsets everywhere.
const (
	utmpTypeOffset  = 0  // int16
	utmpUserOffset  = 44 // char[32]
	utmpUserLen     = 32
	utmpUserProcess = 7 // USER_PROCESS: a logged-in session
)

var utmpEntrySize = utmpRecordSize(runtime.GOARCH)

// utmpRecordSize returns sizeof(struct utmp): 64-bit ARM uses 64-bit session
// and time fields, the other supported architectures keep the 32-bit layout.
func utmpRecordSize(goarch string) int {
	if goarch == "arm64" {
		return 400
	}
	return 384
}

// countUserSessions returns the number of USER_PROCESS records in raw utmp
// data, matching the "who | wc -l" session count.
func countUserSessions(data []byte) int {
	count := 0
	for off := 0; off+utmpEntrySize <= len(data); off += utmpEntrySize {
		utType := binary.NativeEndian.Uint16(data[off+utmpTypeOffset:])
		if utType != utmpUserProcess {
			continue
		}
		if nullString(data[off+utmpUserOffset:off+utmpUserOffset+utmpUserLen]) != "" {
			count++
		}
	}
	return count
}

func loggedInUsers() (string, error) {
	var lastErr error
	for _, path := range utmpPaths {
		data, err := os.ReadFile(path)
		if err != nil {
			lastErr = err
			continue
		}
		return strconv.Itoa(countUserSessions(data)), nil
	}
	return "", lastErr
}

// Quotes ----------------------------------------------------------------

func randomQuote() (string, error) {
	return quotes[rand.IntN(len(quotes))], nil
}

var quotes = []string{
	"Stay positive!",
	"The best way to predict the future is to invent it. — Alan Kay",
	"Simplicity is the soul of efficiency. — Austin Freeman",
	"Talk is cheap. Show me the code. — Linus Torvalds",
	"First, solve the problem. Then, write the code. — John Johnson",
	"Premature optimization is the root of all evil. — Donald Knuth",
	"Make it work, make it right, make it fast. — Kent Beck",
	"Programs must be written for people to read. — Harold Abelson",
	"Good luck!",
	"Have a productive day!",
}
