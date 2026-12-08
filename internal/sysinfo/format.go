package sysinfo

import (
	"bytes"
	"fmt"
	"strings"
	"time"
)

// formatUptime renders a duration like "uptime -p" does (without the "up"
// prefix): weeks, days, hours and minutes, skipping zero-valued units.
func formatUptime(d time.Duration) string {
	if d < 0 {
		d = 0
	}

	totalMinutes := int64(d.Minutes())
	if totalMinutes == 0 {
		return "0 minutes"
	}

	units := []struct {
		name   string
		amount int64
	}{
		{"week", totalMinutes / (7 * 24 * 60)},
		{"day", totalMinutes / (24 * 60) % 7},
		{"hour", totalMinutes / 60 % 24},
		{"minute", totalMinutes % 60},
	}

	parts := make([]string, 0, len(units))
	for _, u := range units {
		if u.amount == 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%d %s", u.amount, plural(u.name, u.amount)))
	}
	return strings.Join(parts, ", ")
}

// plural returns the English singular or plural form of a unit name.
func plural(name string, amount int64) string {
	if amount == 1 {
		return name
	}
	return name + "s"
}

// humanizeBytes renders a byte count in the style of "df -h":
// powers of 1024 with a K, M, G, T, ... suffix.
func humanizeBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%dB", b)
	}

	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit && exp < len("KMGTPE")-1; n /= unit {
		div *= unit
		exp++
	}

	value := float64(b) / float64(div)
	suffix := "KMGTPE"[exp]
	if value >= 9.95 {
		return fmt.Sprintf("%.0f%c", value, suffix)
	}
	return fmt.Sprintf("%.1f%c", value, suffix)
}

// gibibytes renders a kibibyte count as gibibytes with two decimals, e.g.
// "15.60GB". This matches the "free -m" style output the original shell
// commands produced.
func gibibytes(kib uint64) string {
	return fmt.Sprintf("%.2fGB", float64(kib)/1024/1024)
}

// percent formats a used/total ratio as a percentage with two decimals.
func percent(used, total uint64) string {
	if total == 0 {
		return "0.00%"
	}
	return fmt.Sprintf("%.2f%%", float64(used)*100/float64(total))
}

// nullString returns the bytes up to the first NUL as a string.
func nullString(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}
