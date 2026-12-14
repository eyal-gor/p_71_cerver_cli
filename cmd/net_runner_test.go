package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunnerDown(t *testing.T) {
	cases := []struct {
		local, listed, online bool
		running               int
		want                  bool
	}{
		{false, false, false, 0, true}, // no local answer: down
		{true, true, true, 0, false},   // fine
		{true, true, false, 0, true},   // answers here, but out of the pool (2026-12-13)
		{true, true, false, 2, false},  // agents still counted on it: leave it
		{true, false, false, 0, false}, // Cerver unreachable or doesn't list it: trust local
	}
	for _, c := range cases {
		if got := runnerDown(c.local, c.listed, c.online, c.running); got != c.want {
			t.Errorf("runnerDown(%v,%v,%v,%d) = %v, want %v", c.local, c.listed, c.online, c.running, got, c.want)
		}
	}
}

func TestNetworkRestartAskedOnce(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".cerver"), 0o700)
	if networkRestartAsked(home, "") {
		t.Fatal("no request: no restart")
	}
	if !networkRestartAsked(home, "2026-12-14T09:00:00Z") {
		t.Fatal("new request: restart")
	}
	if networkRestartAsked(home, "2026-12-14T09:00:00Z") {
		t.Fatal("same request after the restart: no second restart")
	}
	if !networkRestartAsked(home, "2026-12-14T09:05:00Z") {
		t.Fatal("a later request: restart again")
	}
}
