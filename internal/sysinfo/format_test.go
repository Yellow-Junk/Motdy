package sysinfo

import (
	"testing"
	"time"
)

func TestFormatUptime(t *testing.T) {
	tests := []struct {
		name     string
		duration time.Duration
		want     string
	}{
		{"under a minute", 47 * time.Second, "0 minutes"},
		{"minutes only", 45 * time.Minute, "45 minutes"},
		{"single minute", time.Minute, "1 minute"},
		{"one hour", time.Hour, "1 hour"},
		{"hours and minutes", 90 * time.Minute, "1 hour, 30 minutes"},
		{"days", 2*24*time.Hour + 3*time.Hour + 4*time.Minute, "2 days, 3 hours, 4 minutes"},
		{"single day", 24 * time.Hour, "1 day"},
		{"weeks", 9 * 24 * time.Hour, "1 week, 2 days"},
		{"exactly one week", 7 * 24 * time.Hour, "1 week"},
		{"full stack", (14*24 + 8) * time.Hour, "2 weeks, 8 hours"},
		{"negative clamps to zero", -time.Hour, "0 minutes"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatUptime(tt.duration); got != tt.want {
				t.Errorf("formatUptime(%v) = %q; want %q", tt.duration, got, tt.want)
			}
		})
	}
}

func TestHumanizeBytes(t *testing.T) {
	tests := []struct {
		bytes uint64
		want  string
	}{
		{0, "0B"},
		{512, "512B"},
		{1024, "1.0K"},
		{1536, "1.5K"},
		{10 * 1024, "10K"},
		{2 * 1024 * 1024, "2.0M"},
		{45 << 30, "45G"},
		{223 << 30, "223G"},
		{uint64(1.5 * float64(uint64(1)<<30)), "1.5G"},
		{3 << 40, "3.0T"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			if got := humanizeBytes(tt.bytes); got != tt.want {
				t.Errorf("humanizeBytes(%d) = %q; want %q", tt.bytes, got, tt.want)
			}
		})
	}
}

func TestGibibytes(t *testing.T) {
	tests := []struct {
		kib  uint64
		want string
	}{
		{16777216, "16.00GB"}, // exactly 16 GiB
		{0, "0.00GB"},
		{524288, "0.50GB"},
	}

	for _, tt := range tests {
		if got := gibibytes(tt.kib); got != tt.want {
			t.Errorf("gibibytes(%d) = %q; want %q", tt.kib, got, tt.want)
		}
	}
}

func TestPercent(t *testing.T) {
	tests := []struct {
		used, total uint64
		want        string
	}{
		{3, 16, "18.75%"},
		{16, 16, "100.00%"},
		{0, 16, "0.00%"},
		{0, 0, "0.00%"},
	}

	for _, tt := range tests {
		if got := percent(tt.used, tt.total); got != tt.want {
			t.Errorf("percent(%d, %d) = %q; want %q", tt.used, tt.total, got, tt.want)
		}
	}
}

func TestNullString(t *testing.T) {
	tests := []struct {
		name  string
		input []byte
		want  string
	}{
		{"terminated", []byte{'f', 'o', 'o', 0, 'b', 'a', 'r'}, "foo"},
		{"no terminator", []byte("hello"), "hello"},
		{"empty", []byte{0, 'x'}, ""},
		{"empty slice", []byte{}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nullString(tt.input); got != tt.want {
				t.Errorf("nullString(%v) = %q; want %q", tt.input, got, tt.want)
			}
		})
	}
}
