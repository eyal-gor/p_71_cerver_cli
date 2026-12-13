package cmd

// `cerver run` without --on or --cli picks for itself, from your priorities:
// your computers in the network's order (online first, then the one that is
// on the most; the first is the main computer), and on each one your agent
// tools in your order (cerver prefs). It takes the first pair that is online
// and ready, and moves to the next if it can't start. The gateway only
// stores the lists; all the choosing happens here.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/eyal-gor/p_71_cerver_cli/internal/gateway"
)

type runPrefs struct {
	Tools  []string          `json:"tools"`
	Models map[string]string `json:"models"`
	Saved  bool              `json:"saved"`
}

var defaultRunTools = []string{"claude", "codex", "grok"}

type runChoice struct {
	ComputeID string
	Computer  string
	CLI       string
	Model     string
	Why       string
}

type netOrderEntry struct {
	Name   string `json:"name"`
	Device string `json:"device"`
	Main   bool   `json:"main"`
}

// relayAlive: the relay's heartbeat is recent (status alone can stay "ready"
// long after a relay died).
func relayAlive(c gateway.Compute, now time.Time) bool {
	if c.Provider != "cerver_local_provider" || c.Status != "ready" {
		return false
	}
	t, err := time.Parse(time.RFC3339, c.LastHeartbeatAt)
	return err == nil && now.Sub(t) < 90*time.Second
}

func relayMachine(c gateway.Compute) string { return strings.ToLower(c.Label) }

// autoChoices lists every (computer, tool) pair to try, best first. on and
// cli narrow it when the caller fixed one of them. Pure, for tests.
func autoChoices(computes []gateway.Compute, order []netOrderEntry, prefs runPrefs, on, cli string, now time.Time) []runChoice {
	rank := map[string]int{}
	mainDev := ""
	for i, o := range order {
		rank[strings.ToLower(o.Device)] = i + 1
		if o.Main {
			mainDev = strings.ToLower(o.Device)
		}
	}
	var live []gateway.Compute
	if on != "" {
		if c := gateway.FindCompute(computes, on); c != nil {
			live = []gateway.Compute{*c}
		}
	} else {
		for _, c := range computes {
			if relayAlive(c, now) {
				live = append(live, c)
			}
		}
	}
	// Network order first; relays not on the network after, as listed.
	pos := func(c gateway.Compute) int {
		if r, ok := rank[relayMachine(c)]; ok {
			return r
		}
		return 1000
	}
	for i := 1; i < len(live); i++ {
		for j := i; j > 0 && pos(live[j]) < pos(live[j-1]); j-- {
			live[j], live[j-1] = live[j-1], live[j]
		}
	}
	tools := prefs.Tools
	if len(tools) == 0 {
		tools = defaultRunTools
	}
	if cli != "" {
		tools = []string{cli}
	}
	var out []runChoice
	for _, c := range live {
		has := map[string]bool{}
		for _, t := range c.Capabilities.CliTools {
			has[t] = true
		}
		for ti, t := range tools {
			// An older relay that reports nothing: assume the usual tools.
			if len(c.Capabilities.CliTools) > 0 && !has[t] {
				continue
			}
			why := []string{}
			switch {
			case on != "":
				why = append(why, "you chose this computer")
			case relayMachine(c) == mainDev:
				why = append(why, "main computer")
			case pos(c) < 1000:
				why = append(why, fmt.Sprintf("#%d in your computer order", pos(c)))
			default:
				why = append(why, "online")
			}
			if cli != "" {
				why = append(why, "you chose "+t)
			} else if ti == 0 {
				why = append(why, "your first tool")
			} else {
				why = append(why, fmt.Sprintf("tool #%d in your order", ti+1))
			}
			out = append(out, runChoice{ComputeID: c.ID, Computer: c.Label, CLI: t, Model: prefs.Models[t], Why: strings.Join(why, ", ")})
		}
	}
	return out
}

// planRun fetches the three lists and returns the choices, or a plain
// "what to fix" error when nothing fits.
func planRun(ctx context.Context, gw *gateway.Client, on, cli string) ([]runChoice, error) {
	computes, err := gw.ListComputes(ctx)
	if err != nil {
		return nil, err
	}
	var net struct {
		Order []netOrderEntry `json:"order"`
	}
	_ = gw.Do(ctx, "GET", "/v2/net", nil, &net) // not on the network: relays as listed
	var prefs runPrefs
	_ = gw.Do(ctx, "GET", "/v2/prefs", nil, &prefs) // older gateway: defaults
	choices := autoChoices(computes, net.Order, prefs, on, cli, time.Now())
	if len(choices) == 0 {
		switch {
		case on != "" && gateway.FindCompute(computes, on) == nil:
			return nil, fmt.Errorf("no computer matching %q (try `cerver computes`)", on)
		case on != "":
			return nil, fmt.Errorf("%s doesn't have %s ready. Cerver app › Provisioning on that computer", on, firstNonEmpty(cli, "an agent tool"))
		case cli != "":
			return nil, fmt.Errorf("none of your online computers has %s ready. Install it from Provisioning in the Cerver app, or try another tool", cli)
		default:
			return nil, fmt.Errorf("none of your computers is online with an agent tool ready. Open the Cerver app on one: Provisioning › Claude Code › Install and sign in")
		}
	}
	return choices, nil
}

// Prefs: cerver prefs [tools a,b,c | model <tool> <model|default>]
func Prefs(args []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	gw, err := netGateway(ctx)
	if err != nil {
		return err
	}
	var p runPrefs
	switch {
	case len(args) == 0:
		if err := gw.Do(ctx, "GET", "/v2/prefs", nil, &p); err != nil {
			return err
		}
	case args[0] == "tools" && len(args) == 2:
		if err := gw.Do(ctx, "PUT", "/v2/prefs", map[string]any{"tools": strings.Split(args[1], ",")}, &p); err != nil {
			return err
		}
	case args[0] == "model" && len(args) == 3:
		if err := gw.Do(ctx, "PUT", "/v2/prefs", map[string]any{"models": map[string]string{args[1]: args[2]}}, &p); err != nil {
			return err
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: cerver prefs                       # show\n       cerver prefs tools claude,codex    # the order to try agent tools\n       cerver prefs model claude opus     # a model for one tool (\"default\" to clear)")
		return fmt.Errorf("unknown: cerver prefs %s", strings.Join(args, " "))
	}
	fmt.Printf("tools   %s\n", strings.Join(p.Tools, ", "))
	ms := []string{}
	for _, t := range p.Tools {
		m := p.Models[t]
		if m == "" {
			m = "default"
		}
		ms = append(ms, t+": "+m)
	}
	fmt.Printf("models  %s\n", strings.Join(ms, " · "))
	fmt.Println("Used by `cerver run` (and the Telegram bot) when you don't pass --on / --cli.")
	return nil
}

// notSignedIn: the whole reply is an agent's "log in first" message (short,
// so a real answer that mentions logging in doesn't count). Pure, for tests.
func notSignedIn(reply string) bool {
	r := strings.ToLower(strings.TrimSpace(reply))
	if r == "" || len(r) > 300 {
		return false
	}
	for _, p := range []string{"please run /login", "not logged in", "invalid api key", "oauth token has expired", "please log in", "please sign in", "run codex login", "401 unauthorized"} {
		if strings.Contains(r, p) {
			return true
		}
	}
	return false
}

func toolLabel(cli string) string {
	switch cli {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "grok":
		return "Grok"
	}
	return cli
}
