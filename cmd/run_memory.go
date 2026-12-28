package cmd

// `cerver run --on e2b --memory ~/Code/shop "…"`: a rented computer starts
// empty. This gives it the notes of one project for the job, brings home what
// the agent learned, and takes the notes off it again. The computer gets no
// pass to your memory: this computer does the bringing and the fetching.

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/eyal-gor/p_71_cerver_cli/internal/gateway"
	"github.com/eyal-gor/p_71_cerver_cli/internal/memsync"
)

// The name Cerver gives a computer it rents.
var rentedLabel = regexp.MustCompile(`^(e2b|vercel|daytona|modal|boat|cloudflare)-[0-9a-f]{6,}$`)

type carriedJob struct {
	gw      *gateway.Client
	id      string
	name    string
	fresh   bool // this run started the computer, so it also stops it
	carried *memsync.Carried
	say     func(format string, a ...any)
	quit    chan struct{}
	done    chan struct{}
	took    map[string]bool // what came home, by round and by the end
	last    time.Time       // when it last came home
}

// A rented computer can go off in the middle of a job (a free one lives only
// some minutes), so what it learned comes home while it works too.
const memoryRound = 15 * time.Second

func (j *carriedJob) keepFetching() {
	j.quit, j.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(j.done)
		for {
			select {
			case <-j.quit:
				return
			case <-time.After(memoryRound):
				_ = j.fetch() // the next round, or the end, tries again
			}
		}
	}()
}

func (j *carriedJob) fetch() error {
	r, err := j.carried.Fetch()
	if err != nil {
		return err
	}
	j.last = time.Now()
	for _, f := range r.Came {
		j.took[f] = true
	}
	for _, p := range r.Problems {
		j.say("  not taken: %s", p)
	}
	return nil
}

// memoryFor opens the notes to carry, before anything is started.
func memoryFor(folder, on, cli string) (*memsync.Store, error) {
	if on == "" {
		return nil, fmt.Errorf("--memory is for a rented computer: say which one with --on (for example --on provider_e2b). Your own computers share memory with `cerver memory install`")
	}
	if cli != "claude" {
		return nil, fmt.Errorf("--memory works with claude for now, not %s", cli)
	}
	if strings.HasPrefix(folder, "~/") {
		folder = home() + folder[1:]
	}
	share, err := memsync.NotesShare(home(), folder)
	if err != nil {
		return nil, err
	}
	s, err := memsync.Open(home(), share)
	if err != nil {
		return nil, err
	}
	m, err := s.Manifest()
	if err != nil {
		return nil, err
	}
	if len(m.Files) == 0 {
		return nil, fmt.Errorf("no notes on this computer for %s", folder)
	}
	return s, nil
}

// carryMemory brings the notes to the session's computer. before is the list
// of computers from before the session started.
func carryMemory(ctx context.Context, gw *gateway.Client, sessionID string, s *memsync.Store, before []gateway.Compute, say func(string, ...any)) (*carriedJob, error) {
	name := ""
	sess, err := gw.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	now, err := gw.ListComputes(ctx)
	if err != nil {
		return nil, err
	}
	// Only a computer rented for this account: never a person's own machine,
	// and never one that somebody else shares.
	for _, c := range now {
		if c.ID == sess.ComputeID && c.Scope == "private" {
			name = c.Label
		}
	}
	if !rentedLabel.MatchString(name) {
		return nil, fmt.Errorf("--memory is only for a computer you rent through Cerver; this session is on %s", firstNonEmpty(name, sess.ComputeID))
	}
	j := &carriedJob{gw: gw, id: sess.ComputeID, name: name, fresh: true, say: say, took: map[string]bool{}}
	for _, c := range before {
		if c.ID == j.id {
			j.fresh = false
		}
	}
	box, err := gw.ComputeShell(ctx, j.id)
	if err != nil {
		j.stop()
		return nil, err
	}
	start := time.Now()
	j.carried, err = memsync.Carry(s, func(script string) (string, error) {
		// The way back must also work after the job ran out of time.
		c, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		return box.Run(c, script)
	})
	if err != nil {
		j.stop()
		return nil, err
	}
	say("→ memory: %s, %d files on %s (%.0f s)", memsync.Say(s.Share), j.carried.Files, j.name, time.Since(start).Seconds())
	if len(j.carried.Held) > 0 {
		say("  stayed home, a key or password seems to be in them: %s", strings.Join(j.carried.Held, ", "))
	}
	j.keepFetching()
	return j, nil
}

// finish brings home what was learned and leaves nothing behind.
func (j *carriedJob) finish() error {
	close(j.quit)
	<-j.done
	if err := j.fetch(); err != nil {
		when := "nothing it wrote is home"
		if !j.last.IsZero() {
			when = "what it wrote until " + j.last.Format("15:04:05") + " is home"
		}
		return fmt.Errorf("%s can't be reached any more; %s: %w", j.name, when, err)
	}
	j.say("← memory: %d new or changed", len(j.took))
	if j.fresh {
		return j.stop()
	}
	if err := j.carried.Wipe(); err != nil {
		return fmt.Errorf("the notes are still on %s: %w", j.name, err)
	}
	j.say("  notes removed from %s; it was already on, so it stays on", j.name)
	return nil
}

func (j *carriedJob) stop() error {
	if !j.fresh {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := j.gw.StopCompute(ctx, j.id); err != nil {
		return fmt.Errorf("%s did not stop: %w", j.name, err)
	}
	j.say("  %s is off; its copy is gone", j.name)
	return nil
}

func sayErr(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) }
