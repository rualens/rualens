package safehttp

import (
	"net/netip"
	"testing"
)

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.215.14":        true,
		"2606:4700::1111":      true,
		"127.0.0.1":            false,
		"::1":                  false,
		"10.1.2.3":             false,
		"172.16.0.1":           false,
		"192.168.1.1":          false,
		"169.254.169.254":      false,
		"100.64.0.1":           false,
		"0.0.0.0":              false,
		"224.0.0.1":            false,
		"fd00::1":              false,
		"fe80::1":              false,
		"::ffff:127.0.0.1":     false,
		"::ffff:93.184.215.14": true,
		"0.1.2.3":              false,
		"192.0.0.8":            false,
		"192.0.2.1":            false,
		"192.88.99.1":          false,
		"198.18.0.1":           false,
		"198.19.255.254":       false,
		"198.51.100.2":         false,
		"203.0.113.7":          false,
		"240.0.0.1":            false,
		"255.255.255.255":      false,
		"198.20.0.1":           true,
		"203.0.114.1":          true,
		"64:ff9b::7f00:1":      false,
		"64:ff9b::c633:6402":   false,
		"64:ff9b::5db8:d70e":   true,
		"64:ff9b:1::1":         false,
		"100::1":               false,
		"2001::1":              false,
		"2001:db8::1":          false,
		"2002:7f00:1::1":       false,
		"3fff::1":              false,
		"5f00::1":              false,
		"fec0::1":              false,
		"2001:4860:4860::8888": true,
	} {
		if got := IsPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("IsPublic(%s) = %v, want %v", addr, got, want)
		}
	}
}
