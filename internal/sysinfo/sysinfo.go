// Package sysinfo provides built-in template variables that gather system
// information natively in Go, without invoking external commands.
//
// Each variable is resolved lazily: only variables actually referenced by
// the template (or needed by a dynamic command's switch_var) are evaluated.
package sysinfo

import "sort"

// Provider resolves a template variable to its string value.
type Provider func() (string, error)

// Variable describes a built-in template variable.
type Variable struct {
	// Description is a short, human-readable explanation for -list output.
	Description string
	// Provider computes the variable's value.
	Provider Provider
}

// Variables is the registry of built-in template variables.
var Variables = map[string]Variable{
	// Identity.
	"Hostname":  {"Hostname of this machine", hostname},
	"User":      {"Name of the user running motdy", userName},
	"HomeDir":   {"Home directory of the user running motdy", homeDir},
	"Shell":     {"Login shell of the user running motdy ($SHELL)", shell},
	"OSRelease": {"Operating system name, e.g. \"Fedora Linux 42\" (PRETTY_NAME)", osRelease},
	"DistroID":  {"Distribution ID from /etc/os-release, e.g. \"fedora\", \"ubuntu\" (useful for switch_var)", distroID},
	"Kernel":    {"Kernel release, equivalent to uname -r", kernel},
	"Arch":      {"Machine architecture, e.g. amd64, arm64", arch},

	// Time.
	"Date":          {"Current date, e.g. \"Friday, October 02, 2026\"", currentDate},
	"Time":          {"Current time, e.g. \"14:03:22 CEST\"", currentTime},
	"Weekday":       {"Current day of the week, e.g. \"Friday\"", weekday},
	"Timezone":      {"Local timezone abbreviation, e.g. \"CEST\"", timezone},
	"Uptime":        {"Time since boot, e.g. \"3 days, 2 hours, 15 minutes\"", uptime},
	"UptimeSeconds": {"Seconds since boot", uptimeSeconds},
	"BootTime":      {"Timestamp of the last boot", bootTime},

	// Load & resources.
	"LoadAvg":       {"1, 5 and 15 minute load averages, e.g. \"0.15 0.10 0.08\"", loadAvg},
	"Load1":         {"1 minute load average", load1},
	"Load5":         {"5 minute load average", load5},
	"Load15":        {"15 minute load average", load15},
	"Processes":     {"Number of running processes", processes},
	"CPUCores":      {"Number of logical CPU cores", cpuCores},
	"CPUModel":      {"CPU model name", cpuModel},
	"MemoryUsage":   {"Memory usage summary, e.g. \"20.50% (3.20GB / 15.60GB)\"", memoryUsage},
	"MemoryPercent": {"Used memory percentage, e.g. \"20.50%\"", memoryPercent},
	"MemoryTotal":   {"Total memory, e.g. \"15.60GB\"", memoryTotal},
	"MemoryUsed":    {"Used memory, e.g. \"3.20GB\"", memoryUsed},
	"SwapUsage":     {"Swap usage summary, e.g. \"4.00% (0.10GB / 2.00GB)\"", swapUsage},
	"DiskUsage":     {"Root filesystem usage, e.g. \"45G / 223G (21%)\"", diskUsage},
	"DiskPercent":   {"Root filesystem usage percentage, e.g. \"21%\"", diskPercent},
	"DiskTotal":     {"Root filesystem size, e.g. \"223G\"", diskTotal},
	"DiskUsed":      {"Root filesystem used space, e.g. \"45G\"", diskUsed},

	// Network.
	"PrivateIp":     {"Non-loopback interface addresses, e.g. \"eth0: 192.168.1.5\"", privateIPs},
	"PublicIp":      {"Public IPv4 address (requires internet access)", publicIP},
	"Nameservers":   {"Configured DNS resolvers from /etc/resolv.conf", nameservers},
	"LoggedInUsers": {"Number of active login sessions", loggedInUsers},
	"SSHClient":     {"Client IP of the current SSH connection, if any", sshClient},

	// Fun.
	"RandomQuote": {"A random motivational quote", randomQuote},
}

// Names returns the sorted list of built-in variable names.
func Names() []string {
	names := make([]string, 0, len(Variables))
	for name := range Variables {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Slow reports whether resolving a built-in takes long enough that it is
// gathered in the background rather than when a shell opens.
func Slow(name string) bool {
	return name == "PublicIp"
}
