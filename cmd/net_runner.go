package cmd

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eyal-gor/p_71_cerver_cli/internal/gateway"
)

// The network service looks after this computer's agent runner (the relay).
// The two are separate: the network runs as admin, the runner as you. On
// 2026-12-13 the runner on a Mac mini broke (its Python was in a cache that got
// cleaned) and stayed out of the pool all night while the network kept the
// computer reachable. Now the network service:
//
//   - checks the runner every minute and restarts it after 3 minutes down
//     (then waits 10 minutes before trying again), and
//   - restarts it when you ask from another device (Cerver app → Restart
//     runner), which reaches it in its next check-in.
//
// Restarting only ever restarts your own runner service, as you. It runs
// nothing else.

const (
	runnerDownChecks = 3                // minutes down before restarting
	runnerCooldown   = 10 * time.Minute // between automatic restarts
	runnerHealthURL  = "http://127.0.0.1:18081/health"
)

type runnerWatch struct {
	gw       *gateway.Client
	home     string
	log      func(string, ...any)
	down     int
	lastAuto time.Time
	seenFile string
	mu       sync.Mutex // check runs off the service's loop; requested on it
}

func newRunnerWatch(gw *gateway.Client, home string, log func(string, ...any)) *runnerWatch {
	return &runnerWatch{gw: gw, home: home, log: log, seenFile: filepath.Join(home, ".cerver", "runner-restart-seen")}
}

// runnerDown decides, from what the computer itself and Cerver say, whether
// the runner is down. Pure, for tests.
//   - local: the runner's own health check answered.
//   - listed/online/running: Cerver's view of this computer (listed=false when
//     Cerver doesn't know it or couldn't be asked; then only local counts).
func runnerDown(local, listed, online bool, running int) bool {
	if !local {
		return true
	}
	return listed && !online && running == 0
}

// check runs every minute.
func (w *runnerWatch) check(ctx context.Context) {
	if runtime.GOOS == "windows" || !relayInstalled() {
		return // no runner set up here (or the Cerver app looks after it, on Windows)
	}
	if !w.mu.TryLock() {
		return // the last check is still going
	}
	defer w.mu.Unlock()
	listed, online, running := w.poolView(ctx)
	if !runnerDown(runnerHealthy(), listed, online, running) {
		w.down = 0
		return
	}
	w.down++
	if w.down < runnerDownChecks || time.Since(w.lastAuto) < runnerCooldown {
		return
	}
	w.lastAuto = time.Now()
	w.down = 0
	if err := w.restart(); err != nil {
		w.log("Agent runner: down for %d minutes; couldn't restart it: %v", runnerDownChecks, err)
	} else {
		w.log("Agent runner: down for %d minutes; restarted it.", runnerDownChecks)
	}
}

// requested acts on a restart you asked for from another device (once per request).
func (w *runnerWatch) requested(at string) {
	if at == "" || runtime.GOOS == "windows" {
		return
	}
	if b, _ := os.ReadFile(w.seenFile); strings.TrimSpace(string(b)) == at {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if os.WriteFile(w.seenFile, []byte(at+"\n"), 0o600) == nil {
		chownLike(w.seenFile, w.home)
	}
	if !relayInstalled() {
		w.log("Agent runner: restart asked, but no runner is set up on this computer (cerver relay install).")
		return
	}
	if err := w.restart(); err != nil {
		w.log("Agent runner: restart asked; couldn't: %v", err)
	} else {
		w.lastAuto = time.Now()
		w.down = 0
		w.log("Agent runner: restarted, as asked from your Cerver app.")
	}
}

func runnerHealthy() bool {
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get(runnerHealthURL)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < 500
}

// poolView: is this computer online in your pool, and how many agents run on it.
func (w *runnerWatch) poolView(ctx context.Context) (listed, online bool, running int) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out struct {
		Machines []struct {
			Name      string `json:"name"`
			RelayName string `json:"relay_name"`
			Mine      bool   `json:"mine"`
			Online    bool   `json:"online"`
			Running   int    `json:"running"`
		} `json:"machines"`
	}
	if err := w.gw.Do(ctx, "GET", "/v2/pool", nil, &out); err != nil {
		return false, false, 0
	}
	name := relayDefaultName()
	for _, m := range out.Machines {
		if m.Mine && (strings.EqualFold(m.RelayName, name) || strings.EqualFold(m.Name, name)) {
			return true, m.Online, m.Running
		}
	}
	return false, false, 0
}

// restart restarts the runner service as the person who owns home (this
// service runs as admin).
func (w *runnerWatch) restart() error {
	uid := ownerUID(w.home)
	switch runtime.GOOS {
	case "darwin":
		label := relayLabel
		if _, err := os.Stat(relayPlist()); err != nil {
			label = relayOldLabel
		}
		return exec.Command("launchctl", "kickstart", "-k", "gui/"+strconv.Itoa(uid)+"/"+label).Run()
	case "linux":
		cmd := exec.Command("systemctl", "--user", "restart", relayLinuxUnit)
		cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR=/run/user/"+strconv.Itoa(uid))
		runAsOwnerOf(cmd, w.home)
		return cmd.Run()
	}
	return nil
}

// networkRestartAsked: a new request to restart this network service. It is
// remembered before acting, so the restarted service doesn't act on it again.
func networkRestartAsked(home, at string) bool {
	if at == "" {
		return false
	}
	seen := filepath.Join(home, ".cerver", "network-restart-seen")
	if b, _ := os.ReadFile(seen); strings.TrimSpace(string(b)) == at {
		return false
	}
	if os.WriteFile(seen, []byte(at+"\n"), 0o600) != nil {
		return false // can't remember it: don't risk restarting over and over
	}
	chownLike(seen, home)
	return true
}
