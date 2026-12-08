package sysinfo

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// publicIPEndpoint returns the service used to resolve the public IPv4
// address. It can be overridden with the MOTDY_PUBLIC_IP_URL environment
// variable.
func publicIPEndpoint() string {
	if env := os.Getenv("MOTDY_PUBLIC_IP_URL"); env != "" {
		return env
	}
	return "https://api.ipify.org"
}

// publicIPClient is shared so the timeout applies to every lookup.
var publicIPClient = &http.Client{Timeout: 3 * time.Second}

// privateIPs lists every non-loopback, globally routable address of the form
// "iface: address", matching the original `ip addr` one-liner.
func privateIPs() (string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}

	addresses := make([]string, 0, len(ifaces))
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch a := addr.(type) {
			case *net.IPNet:
				ip = a.IP
			case *net.IPAddr:
				ip = a.IP
			}
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || !ip.IsGlobalUnicast() {
				continue
			}
			addresses = append(addresses, iface.Name+": "+ip.String())
		}
	}
	if len(addresses) == 0 {
		return "", errors.New("no active non-loopback interfaces")
	}
	return strings.Join(addresses, ", "), nil
}

func publicIP() (string, error) {
	resp, err := publicIPClient.Get(publicIPEndpoint())
	if err != nil {
		return "", fmt.Errorf("resolve public IP: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("resolve public IP: unexpected status %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return "", fmt.Errorf("resolve public IP: %w", err)
	}
	// Reject captive-portal pages and anything else that is not an address,
	// which would otherwise be printed to the terminal verbatim.
	ip := net.ParseIP(strings.TrimSpace(string(body)))
	if ip == nil {
		return "", errors.New("resolve public IP: response is not an IP address")
	}
	return ip.String(), nil
}

// parseResolvConf extracts the nameserver addresses from resolv.conf data.
func parseResolvConf(data []byte) []string {
	var servers []string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "nameserver" {
			servers = append(servers, fields[1])
		}
	}
	return servers
}

func nameservers() (string, error) {
	data, err := os.ReadFile(resolvConfPath)
	if err != nil {
		return "", err
	}
	servers := parseResolvConf(data)
	if len(servers) == 0 {
		return "", errors.New("no nameservers configured")
	}
	return strings.Join(servers, ", "), nil
}

// sshClient returns the client address of the current SSH session, derived
// from SSH_CONNECTION or SSH_CLIENT ("clientIP clientPort serverIP serverPort").
func sshClient() (string, error) {
	for _, env := range []string{"SSH_CONNECTION", "SSH_CLIENT"} {
		if fields := strings.Fields(os.Getenv(env)); len(fields) > 0 {
			return fields[0], nil
		}
	}
	return "", errors.New("not an SSH session")
}
