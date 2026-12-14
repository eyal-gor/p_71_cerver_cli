package cmd

import "testing"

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
