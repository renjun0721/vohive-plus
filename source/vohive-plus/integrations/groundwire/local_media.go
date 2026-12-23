package main

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

func loopbackMediaTarget(address string) (string, int, error) {
	host, rawPort, err := net.SplitHostPort(address)
	if err != nil {
		return "", 0, err
	}
	ip := net.ParseIP(host)
	port, err := strconv.Atoi(rawPort)
	if err != nil || ip == nil || ip.To4() == nil || !ip.IsLoopback() || port < 1024 || port > 65535 {
		return "", 0, fmt.Errorf("backend media override requires an IPv4 loopback address and valid port")
	}
	return ip.String(), port, nil
}

// VoHive's browser SDP advertises its public VPS relay. This sidecar uses the
// same authenticated backend on the same host, whose UDP mux is locally bound.
// Replace only this client's remote ICE transport address, keeping ICE/DTLS
// credentials and the production browser configuration unchanged.
func localBackendAnswer(raw, address string) (string, error) {
	host, port, err := loopbackMediaTarget(address)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	found := false
	for _, line := range lines {
		if strings.HasPrefix(line, "a=candidate:") {
			fields := strings.Fields(line)
			if len(fields) < 8 {
				return "", fmt.Errorf("invalid backend ICE candidate")
			}
			if fields[1] == "1" && strings.EqualFold(fields[2], "udp") && !found {
				out = append(out, fmt.Sprintf("a=candidate:localbackend 1 udp 2130706431 %s %d typ host", host, port))
				found = true
			}
			continue
		}
		if strings.HasPrefix(line, "a=remote-candidates:") {
			continue
		}
		out = append(out, line)
	}
	if !found {
		return "", fmt.Errorf("backend SDP contains no component-1 UDP ICE candidate")
	}
	return strings.Join(out, "\r\n"), nil
}
