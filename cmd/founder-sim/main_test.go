package main

import "testing"

// TestLocalAgentsAddrOK: FOUNDER_SIM_ALLOW_LOCAL_AGENTS=1 lets a claude
// subprocess run billed to whoever is logged into Claude Code on this
// machine, so it must only ever be served on loopback — never the ":8080"
// default, which listens on every interface and would let anyone on the
// same network trigger it too (finding).
func TestLocalAgentsAddrOK(t *testing.T) {
	cases := []struct {
		addr string
		ok   bool
	}{
		{"127.0.0.1:8080", true},
		{"localhost:8080", true},
		{"[::1]:8080", true},
		{":8080", false},        // every interface: the documented default
		{"0.0.0.0:8080", false}, // every interface, explicit
		{"::8080", false},       // not a valid host:port; SplitHostPort errors
		{"192.168.1.5:8080", false},
	}
	for _, c := range cases {
		ok, err := localAgentsAddrOK(c.addr)
		if c.addr == "::8080" {
			if err == nil {
				t.Errorf("localAgentsAddrOK(%q): expected a SplitHostPort error", c.addr)
			}
			continue
		}
		if err != nil {
			t.Errorf("localAgentsAddrOK(%q): unexpected error %v", c.addr, err)
			continue
		}
		if ok != c.ok {
			t.Errorf("localAgentsAddrOK(%q) = %v, want %v", c.addr, ok, c.ok)
		}
	}
}
