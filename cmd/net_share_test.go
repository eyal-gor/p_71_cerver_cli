package cmd

import (
	"net"
	"testing"
)

func addr(cidr string) net.Addr {
	ip, n, _ := net.ParseCIDR(cidr)
	n.IP = ip
	return n
}

// Rule 1: the file is served only on this device's Cerver network address.
func TestNetOwnAddress(t *testing.T) {
	got := netOwnAddress([]net.Addr{addr("127.0.0.1/8"), addr("192.168.1.102/24"), addr("100.96.0.2/32")})
	if got != "100.96.0.2" {
		t.Fatalf("want the Cerver network address, got %q", got)
	}
	// A device that is not on the network has no address to share on; another
	// 100.x network (not Cerver's) does not count.
	if got := netOwnAddress([]net.Addr{addr("192.168.1.102/24"), addr("100.70.1.1/32")}); got != "" {
		t.Fatalf("want no address, got %q", got)
	}
}

// Rule 2: the link is one working link, also for a name with spaces.
func TestShareURL(t *testing.T) {
	if got := shareURL("100.96.0.2", 8799, "Kompany.apk"); got != "http://100.96.0.2:8799/Kompany.apk" {
		t.Fatal(got)
	}
	if got := shareURL("100.96.0.2", 8799, "my report.pdf"); got != "http://100.96.0.2:8799/my%20report.pdf" {
		t.Fatal(got)
	}
}
