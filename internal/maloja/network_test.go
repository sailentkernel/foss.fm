package maloja

import (
	"net/netip"
	"testing"
)

func TestAccountDestinationPolicy(t *testing.T) {
	trusted := []netip.Prefix{
		netip.MustParsePrefix("192.168.10.21/32"),
		netip.MustParsePrefix("fd00:ec2::/64"),
		netip.MustParsePrefix("169.254.0.0/16"),
	}
	for _, item := range []struct {
		address string
		allowed bool
	}{
		{"93.184.216.34", true},
		{"2606:4700::1111", true},
		{"192.168.10.21", true},
		{"fd00:ec2::22", true},
		{"192.168.10.20", false},
		{"127.0.0.1", false},
		{"100.100.100.200", false},
		{"::ffff:127.0.0.1", false},
		{"64:ff9b::a9fe:a9fe", false},
		{"169.254.169.254", false},
		{"fd00:ec2::254", false},
		{"168.63.129.16", false},
		{"fe80::1%eth0", false},
	} {
		if got := AllowedAddress(netip.MustParseAddr(item.address), trusted); got != item.allowed {
			t.Errorf("%s allowed = %t, want %t", item.address, got, item.allowed)
		}
	}
}
