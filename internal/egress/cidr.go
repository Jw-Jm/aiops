package egress

import (
	"errors"
	"net"
	"strconv"
	"strings"
)

func AllowedCIDRs(raw string) (func(string) bool, error) {
	allow := func(string) bool { return false }
	if raw == "" {
		return allow, nil
	}
	var ranges []*net.IPNet
	for _, item := range strings.Split(raw, ",") {
		_, network, err := net.ParseCIDR(strings.TrimSpace(item))
		if err != nil {
			return nil, errors.New("invalid egress CIDR")
		}
		ranges = append(ranges, network)
	}
	return func(host string) bool {
		host = strings.Trim(host, "[]")
		ip := net.ParseIP(host)
		if ip == nil {
			return false
		}
		for _, network := range ranges {
			if network.Contains(ip) {
				return true
			}
		}
		return false
	}, nil
}

func AllowedPorts(raw string) (func(string) bool, error) {
	values := map[string]bool{}
	if raw != "" {
		for _, item := range strings.Split(raw, ",") {
			value, err := strconv.Atoi(strings.TrimSpace(item))
			if err != nil || value < 1 || value > 65535 {
				return nil, errors.New("invalid egress port")
			}
			values[strconv.Itoa(value)] = true
		}
	}
	return func(port string) bool { return values[port] }, nil
}
