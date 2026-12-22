package session

import (
	"net"
	"testing"
)

func mustParseCIDR(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	_, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatalf("ParseCIDR(%q): %v", cidr, err)
	}
	return ipnet
}

func TestIsSameLANIP(t *testing.T) {
	subnets := []*net.IPNet{
		mustParseCIDR(t, "192.168.1.10/24"),
		mustParseCIDR(t, "fe80::1/64"),
		mustParseCIDR(t, "fd00:1234::5/64"),
		// Zero-prefix default routes must always be ignored.
		mustParseCIDR(t, "0.0.0.0/0"),
		mustParseCIDR(t, "::/0"),
		nil,
	}

	tests := []struct {
		name string
		ip   string
		want bool
	}{
		{name: "loopback v4", ip: "127.0.0.1", want: true},
		{name: "loopback v6", ip: "::1", want: true},
		{name: "same v4 subnet", ip: "192.168.1.25", want: true},
		{name: "same v4 subnet with whitespace", ip: "  192.168.1.254  ", want: true},
		{name: "ipv4-mapped v6 in same subnet", ip: "::ffff:192.168.1.42", want: true},
		{name: "ipv4-mapped v6 loopback", ip: "::ffff:127.0.0.1", want: true},
		{name: "different private v4 subnet", ip: "192.168.2.10", want: false},
		{name: "different rfc1918 range", ip: "10.88.4.12", want: false},
		{name: "public v4 ignored despite /0 mask", ip: "8.8.8.8", want: false},
		{name: "same v6 ula subnet", ip: "fd00:1234::99", want: true},
		{name: "same v6 link-local with zone", ip: "fe80::20%en0", want: true},
		{name: "different v6 subnet", ip: "fd00:9999::1", want: false},
		{name: "public v6 ignored despite /0 mask", ip: "2001:4860:4860::8888", want: false},
		{name: "empty string", ip: "", want: false},
		{name: "invalid ip", ip: "not-an-ip", want: false},
		{name: "unspecified v4", ip: "0.0.0.0", want: false},
		{name: "unspecified v6", ip: "::", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isSameLANIP(tc.ip, subnets); got != tc.want {
				t.Fatalf("isSameLANIP(%q) = %v, want %v", tc.ip, got, tc.want)
			}
		})
	}
}
