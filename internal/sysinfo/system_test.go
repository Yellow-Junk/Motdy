package sysinfo

import (
	"encoding/binary"
	"testing"
)

const osReleaseFixture = `NAME="Fedora Linux"
VERSION="42 (Workstation Edition)"
ID=fedora
PRETTY_NAME="Fedora Linux 42 (Workstation Edition)"
ANSI_COLOR="0;38;2;60;110;180"
`

func TestParseOSRelease(t *testing.T) {
	tests := []struct {
		key  string
		want string
		ok   bool
	}{
		{"ID", "fedora", true},
		{"NAME", "Fedora Linux", true},
		{"PRETTY_NAME", "Fedora Linux 42 (Workstation Edition)", true},
		{"VERSION_ID", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			got, ok := parseOSRelease([]byte(osReleaseFixture), tt.key)
			if ok != tt.ok {
				t.Fatalf("parseOSRelease(%q) ok = %v; want %v", tt.key, ok, tt.ok)
			}
			if got != tt.want {
				t.Errorf("parseOSRelease(%q) = %q; want %q", tt.key, got, tt.want)
			}
		})
	}
}

const meminfoFixture = `MemTotal:       16777216 kB
MemFree:         4194304 kB
MemAvailable:   12582912 kB
Buffers:          524288 kB
Cached:          4194304 kB
SwapTotal:       2097152 kB
SwapFree:        1048576 kB
`

func TestParseMeminfo(t *testing.T) {
	info := parseMeminfo([]byte(meminfoFixture))

	tests := []struct {
		key  string
		want uint64
	}{
		{"MemTotal", 16777216},
		{"MemAvailable", 12582912},
		{"SwapTotal", 2097152},
		{"SwapFree", 1048576},
	}

	for _, tt := range tests {
		if got := info[tt.key]; got != tt.want {
			t.Errorf("parseMeminfo()[%q] = %d; want %d", tt.key, got, tt.want)
		}
	}
}

func TestParseCPUModel(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"intel", "processor\t: 0\nmodel name\t: Intel(R) Core(TM) i7-12700\n", "Intel(R) Core(TM) i7-12700"},
		{"arm fallback", "Processor\t: ARMv8 Processor rev 1\n", "ARMv8 Processor rev 1"},
		{"hardware fallback", "Hardware\t: BCM2835\n", "BCM2835"},
		{"missing", "vendor_id\t: GenuineIntel\n", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseCPUModel([]byte(tt.input)); got != tt.want {
				t.Errorf("parseCPUModel() = %q; want %q", got, tt.want)
			}
		})
	}
}

// utmpRecord builds one 384-byte utmp record for testing.
func utmpRecord(utType uint16, user string) []byte {
	record := make([]byte, utmpEntrySize)
	binary.NativeEndian.PutUint16(record[utmpTypeOffset:], utType)
	copy(record[utmpUserOffset:utmpUserOffset+utmpUserLen], user)
	return record
}

func TestCountUserSessions(t *testing.T) {
	data := append([]byte{},
		utmpRecord(utmpUserProcess, "karsten")...)
	data = append(data, utmpRecord(2, "LOGIN")...)          // not a user process
	data = append(data, utmpRecord(utmpUserProcess, "")...) // empty user
	data = append(data, utmpRecord(utmpUserProcess, "root")...)
	data = append(data, make([]byte, 10)...) // trailing partial record

	if got := countUserSessions(data); got != 2 {
		t.Errorf("countUserSessions() = %d; want 2", got)
	}
}
