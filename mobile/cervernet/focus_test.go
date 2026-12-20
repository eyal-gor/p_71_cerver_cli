package cervernet

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestFocusOnThePhone(t *testing.T) {
	defer setFocus(json.RawMessage(`{"sites":[],"policy":"off"}`))
	setFocus(json.RawMessage(`{"rules":[{"name":"Social","sites":["instagram","reddit.com"],"policy":"always"},{"name":"Off","sites":["youtube"],"policy":"off"}]}`))
	now := time.Now()
	for _, n := range []string{"instagram.com.", "i.instagram.com.", "WWW.Reddit.com", "old.reddit.com"} {
		if !focusBlocks(n, now) {
			t.Errorf("%s should be blocked", n)
		}
	}
	for _, n := range []string{"youtube.com.", "notinstagram.com.", "example.com", "reddit.com.evil.net"} {
		if focusBlocks(n, now) {
			t.Errorf("%s should not be blocked", n)
		}
	}
	d := &dnsTUN{names: &names{m: map[string]netip.Addr{}}}
	rc, ips := ask(t, d, "i.instagram.com.", dnsmessage.TypeA)
	if rc != dnsmessage.RCodeSuccess || len(ips) != 1 || ips[0] != netip.IPv4Unspecified() {
		t.Errorf("blocked answer: %v %v", rc, ips)
	}
	a := focusApplied(now)
	if a["blocking"] != true || len(a["rules"].([]map[string]any)) != 2 {
		t.Errorf("applied: %v", a)
	}
	setFocus(json.RawMessage(`null`)) // nothing sent: keep what's set
	if !focusBlocks("instagram.com", now) {
		t.Error("null focus must not clear the rules")
	}
}
