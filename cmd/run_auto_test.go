package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/eyal-gor/p_71_cerver_cli/internal/gateway"
)

func relay(id, label string, tools []string, ago time.Duration, now time.Time) gateway.Compute {
	c := gateway.Compute{ID: id, Label: label, Provider: "cerver_local_provider", Status: "ready",
		LastHeartbeatAt: now.Add(-ago).UTC().Format(time.RFC3339)}
	c.Capabilities.CliTools = tools
	return c
}

func TestAutoChoicesFollowsPriorities(t *testing.T) {
	now := time.Now()
	computes := []gateway.Compute{
		relay("laptop", "MacBook-Air-2026", []string{"claude", "codex"}, 10*time.Second, now),
		relay("mini", "Eyals-Mac-mini", []string{"codex"}, 10*time.Second, now), // no claude here
		relay("old", "Old-Box", []string{"claude"}, time.Hour, now),             // offline
	}
	order := []netOrderEntry{{Device: "eyals-mac-mini", Main: true}, {Device: "macbook-air-2026"}}
	got := autoChoices(computes, order, runPrefs{Tools: []string{"claude", "codex"}, Models: map[string]string{"codex": "gpt-5"}}, "", "", now)
	want := []string{"mini/codex", "laptop/claude", "laptop/codex"}
	if len(got) != len(want) {
		t.Fatalf("got %d choices %+v", len(got), got)
	}
	for i, w := range want {
		if got[i].ComputeID+"/"+got[i].CLI != w {
			t.Fatalf("choice %d = %s/%s, want %s", i, got[i].ComputeID, got[i].CLI, w)
		}
	}
	if got[0].Model != "gpt-5" || got[0].Why != "main computer, tool #2 in your order" {
		t.Fatalf("first choice = %+v", got[0])
	}
}

func TestAutoChoicesRespectsFlags(t *testing.T) {
	now := time.Now()
	computes := []gateway.Compute{relay("laptop", "MacBook-Air-2026", []string{"claude", "codex"}, 10*time.Second, now)}
	got := autoChoices(computes, nil, runPrefs{}, "macbook", "codex", now)
	if len(got) != 1 || got[0].CLI != "codex" || got[0].ComputeID != "laptop" {
		t.Fatalf("got %+v", got)
	}
	if n := len(autoChoices(computes, nil, runPrefs{}, "", "grok", now)); n != 0 {
		t.Fatalf("grok isn't ready anywhere, got %d choices", n)
	}
}

func TestNotSignedIn(t *testing.T) {
	for _, r := range []string{"Invalid API key · Please run /login", "Not logged in · Please run /login", "OAuth token has expired. Please run /login"} {
		if !notSignedIn(r) {
			t.Fatalf("missed %q", r)
		}
	}
	for _, r := range []string{"pong", "", "To log in to your bank, open the app. " + strings.Repeat("x", 400)} {
		if notSignedIn(r) {
			t.Fatalf("false alarm on %q", r)
		}
	}
}
