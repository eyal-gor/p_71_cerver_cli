package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eyal-gor/p_71_cerver_cli/internal/gateway"
	"github.com/eyal-gor/p_71_cerver_cli/internal/infisical"
	"github.com/eyal-gor/p_71_cerver_cli/internal/memsync"
)

// Memory keeps what agents know the same on all your computers, so any of
// them can do the same work.
//
//	cerver memory                       # what is shared, and where it lives
//	cerver memory install               # keep this computer's memory in step, also after restarts
//	cerver memory share ~/Code/shop     # share the notes agents keep about a project
//	cerver memory share projects        # the notes of all projects, new ones too
//	cerver memory share skills          # share your personal skills
//	cerver memory unshare <the same>    # stop; every computer keeps its copy
//
// The memory lives on your network's main computer. The others read and write
// it there directly, over your private network. Cerver's cloud keeps no copy.
func Memory(args []string) error {
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "", "status":
		return memoryStatus()
	case "share", "unshare":
		return memoryShare(args, sub == "share")
	case "install":
		return memoryInstall(args)
	case "uninstall":
		return memoryUninstall()
	case "run": // what the service runs
		return memoryRun()
	}
	return fmt.Errorf("unknown: cerver memory %s (try: share, unshare, install, uninstall)", sub)
}

const memoryLabel = "ai.cerver.memory"
const memoryUnit = "cerver-memory.service"

func memoryDir(name string) string { return filepath.Join(home(), ".cerver", "memory", name) }

func readJSON(file string, v any) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
func writeJSON(file string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(file+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".tmp", file)
}

// Shares are written on every computer, so a new main computer knows them.
func localShares() []string {
	var s []string
	_ = readJSON(memoryDir("shares.json"), &s)
	return s
}

// newProjects are the projects here with notes that nobody shared yet, when
// all projects are shared.
func newProjects(shares []string) []string {
	if !slices.Contains(shares, memsync.Projects) {
		return nil
	}
	return slices.DeleteFunc(memsync.FindNotes(home()), func(p string) bool { return slices.Contains(shares, p) })
}

var sharesMu sync.Mutex

func setLocalShare(name string, on bool) error {
	sharesMu.Lock()
	defer sharesMu.Unlock()
	if name != memsync.Projects {
		if _, err := memsync.ShareDir(home(), name); err != nil {
			return err
		}
	}
	s := slices.DeleteFunc(localShares(), func(x string) bool { return x == name })
	if on {
		s = append(s, name)
	}
	slices.Sort(s)
	return writeJSON(memoryDir("shares.json"), s)
}

type memoryNet struct {
	MainName, MainIP, MainID string
	Here                     bool // this computer is the main one
}

type netList struct {
	Nodes []struct {
		IP     string `json:"ip"`
		NodeID string `json:"node_id"`
	} `json:"nodes"`
	Order []struct {
		Name string `json:"name"`
		IP   string `json:"ip"`
		Main bool   `json:"main"`
	} `json:"order"`
}

func memoryOwnIP() string {
	addrs, _ := net.InterfaceAddrs()
	return netOwnAddress(addrs)
}

func memoryWhere(ctx context.Context, token string) (memoryNet, netList, error) {
	var m memoryNet
	var l netList
	own := memoryOwnIP()
	if own == "" {
		return m, l, fmt.Errorf("this computer is not on your Cerver network. Join first: sudo cerver net install")
	}
	if err := gateway.New(token).Do(ctx, "GET", "/v2/net", nil, &l); err != nil {
		return m, l, err
	}
	for _, o := range l.Order {
		if o.Main {
			m.MainName, m.MainIP, m.Here = o.Name, o.IP, o.IP == own
		}
	}
	for _, n := range l.Nodes {
		if n.IP == m.MainIP {
			m.MainID = n.NodeID
		}
	}
	if m.MainIP == "" || m.MainID == "" {
		return m, l, fmt.Errorf("your network has no main computer yet")
	}
	return m, l, nil
}

// sameAccount: a caller belongs here when its Cerver sign-in lists this very
// device (its id is made from the account and the device's key).
type sameAccount struct {
	mu    sync.Mutex
	id    func() string
	known map[string]time.Time
	no    map[string]time.Time
}

func (a *sameAccount) mine(token string) bool {
	key := memsync.Sum([]byte(token))
	a.mu.Lock()
	yes, no := time.Now().Before(a.known[key]), time.Now().Before(a.no[key])
	a.mu.Unlock()
	if yes || no {
		return yes
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var l netList
	err := gateway.New(token).Do(ctx, "GET", "/v2/net", nil, &l)
	ok := false
	for _, n := range l.Nodes {
		ok = ok || err == nil && n.NodeID != "" && n.NodeID == a.id()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if ok {
		a.known[key] = time.Now().Add(10 * time.Minute)
	} else {
		if len(a.no) > 1000 {
			clear(a.no)
		}
		a.no[key] = time.Now().Add(time.Minute)
	}
	return ok
}

type memoryState struct {
	Main     string    `json:"main"`
	Here     bool      `json:"here"`
	Seen     time.Time `json:"seen"`     // last time all was in step
	Problems []string  `json:"problems"` // in words, for the status
}

func memoryRun() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	say := func(f string, a ...any) { fmt.Printf(time.Now().Format("2006-01-02 15:04:05 ")+f+"\n", a...) }
	token, err := infisical.LoadCerverToken(ctx)
	if err != nil || token == "" {
		return fmt.Errorf("sign in first: cerver login (%v)", err)
	}
	exe, _ := os.Executable()
	born := modTime(exe)

	var mu sync.Mutex
	stores := map[string]*memsync.Store{}
	store := func(share string) (*memsync.Store, error) {
		mu.Lock()
		defer mu.Unlock()
		if s := stores[share]; s != nil {
			return s, nil
		}
		s, err := memsync.Open(home(), share)
		if err == nil {
			stores[share] = s
		}
		return s, err
	}

	var where memoryNet
	var looked time.Time
	var server *http.Server
	var servingAt string
	var idMu sync.Mutex
	ownID := ""
	account := &sameAccount{id: func() string { idMu.Lock(); defer idMu.Unlock(); return ownID }, known: map[string]time.Time{}, no: map[string]time.Time{}}
	closeServer := func() {
		if server != nil {
			server.Close()
			server, servingAt = nil, ""
		}
	}
	defer closeServer()
	state := memoryState{}
	_ = readJSON(memoryDir("state.json"), &state)
	last := ""

	round := func() error {
		if time.Since(looked) > time.Minute || where.MainIP == "" {
			c, cancel := context.WithTimeout(ctx, 20*time.Second)
			w, _, err := memoryWhere(c, token)
			cancel()
			if err != nil && where.MainIP == "" {
				return err // Cerver out of reach later: go on with the main computer we know
			}
			if err == nil {
				where, looked = w, time.Now()
			}
		}
		state.Main, state.Here = where.MainName, where.Here
		if where.Here {
			idMu.Lock()
			ownID = where.MainID
			idMu.Unlock()
			if servingAt != where.MainIP {
				closeServer()
				addr := net.JoinHostPort(where.MainIP, memsync.Port)
				ln, err := net.Listen("tcp", addr)
				if err != nil {
					return err
				}
				server = &http.Server{Handler: memsync.Handler(addr, store, localShares, setLocalShare, account.mine), ReadHeaderTimeout: 10 * time.Second}
				servingAt = where.MainIP
				go server.Serve(ln)
				say("the shared memory lives here (%s)", addr)
			}
			for _, p := range newProjects(localShares()) {
				if err := setLocalShare(p, true); err != nil {
					return err
				}
				say("%s: shared now", memsync.Say(p))
			}
			return nil
		}
		closeServer()
		far := memsync.NewRemote(where.MainIP, token)
		shares, err := far.Shares()
		if err != nil {
			return fmt.Errorf("can't reach %s: %w", where.MainName, err)
		}
		for _, p := range newProjects(shares) {
			if err := far.Share(p, true); err != nil {
				return err
			}
			shares = append(shares, p)
		}
		if err := writeJSON(memoryDir("shares.json"), shares); err != nil {
			return err
		}
		// What we agreed on is with this main computer only.
		file := memoryDir("base-" + where.MainID + ".json")
		bases := map[string]*memsync.Base{}
		if err := readJSON(file, &bases); err != nil && !os.IsNotExist(err) {
			return err
		}
		var problems []error
		for _, name := range shares {
			if name == memsync.Projects {
				continue
			}
			s, err := store(name)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			if bases[name] == nil {
				bases[name] = &memsync.Base{}
			}
			r, err := memsync.Sync(s, far, bases[name])
			if r.Took+r.Gave+r.Joined+r.Removed > 0 {
				say("%s: took %d, gave %d, joined %d, removed %d", memsync.Say(name), r.Took, r.Gave, r.Joined, r.Removed)
				if e := writeJSON(file, bases); e != nil {
					return e
				}
			}
			if err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", memsync.Say(name), err))
			}
			for _, p := range r.Problems {
				problems = append(problems, fmt.Errorf("%s: %s", memsync.Say(name), p))
			}
		}
		if err := writeJSON(file, bases); err != nil {
			return err
		}
		return errors.Join(problems...)
	}

	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		err := round()
		now := ""
		state.Problems = nil
		if err != nil {
			now = err.Error()
			state.Problems = strings.Split(now, "\n")
		} else {
			state.Seen = time.Now()
		}
		if now != last && now != "" {
			say("%s", now)
		}
		last = now
		_ = writeJSON(memoryDir("state.json"), state)
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		if t := modTime(exe); !t.IsZero() && !t.Equal(born) {
			say("updated; starting again with the new version")
			return nil // the service manager starts it again
		}
	}
}

func modTime(f string) time.Time {
	if i, err := os.Stat(f); err == nil {
		return i.ModTime()
	}
	return time.Time{}
}

func memoryStatus() error {
	if _, err := os.Stat(memoryServiceFile()); err != nil {
		fmt.Println("Memory is not shared on this computer yet. Start it: cerver memory install")
		return nil
	}
	var st memoryState
	if err := readJSON(memoryDir("state.json"), &st); err != nil {
		fmt.Println("Starting. Look again in a minute.")
		return nil
	}
	if st.Here {
		fmt.Println("The memory of your computers lives here, on the main one.")
	} else {
		fmt.Printf("The memory of your computers lives on %s.\n", st.Main)
	}
	shares := localShares()
	if len(shares) == 0 {
		fmt.Println("Nothing is shared yet. Try: cerver memory share projects, and: cerver memory share skills")
	}
	if slices.Contains(shares, memsync.Projects) {
		fmt.Println("All projects are shared, new ones too.")
	}
	for _, name := range shares {
		if name == memsync.Projects {
			continue
		}
		s, err := memsync.Open(home(), name)
		if err != nil {
			return err
		}
		m, err := s.Manifest()
		if err != nil {
			return err
		}
		n := len(m.Files)
		if name == memsync.Skills {
			top := map[string]bool{}
			for f := range m.Files {
				top[strings.Split(f, "/")[0]] = true
			}
			n = len(top) + len(m.Links)
		}
		fmt.Printf("  %-44s %d\n", memsync.Say(name), n)
	}
	if !st.Here && !st.Seen.IsZero() {
		fmt.Printf("In step %s ago.\n", time.Since(st.Seen).Round(time.Second))
	}
	for _, p := range st.Problems {
		fmt.Println("Problem:", p)
	}
	return nil
}

func memoryShare(args []string, on bool) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: cerver memory share projects | skills | <project folder>")
	}
	name := args[0]
	if name != memsync.Skills && name != memsync.Projects {
		i, err := os.Stat(args[0])
		if err != nil || !i.IsDir() {
			return fmt.Errorf("%s is not a folder", args[0])
		}
		if name, err = memsync.NotesShare(home(), args[0]); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	token, err := infisical.LoadCerverToken(ctx)
	if err != nil {
		return err
	}
	w, _, err := memoryWhere(ctx, token)
	if err != nil {
		return err
	}
	if w.Here {
		err = setLocalShare(name, on)
	} else {
		far := memsync.NewRemote(w.MainIP, token)
		if !on && name != memsync.Projects && name != memsync.Skills {
			if s, e := far.Shares(); e == nil && slices.Contains(s, memsync.Projects) {
				return fmt.Errorf("all projects are shared. To choose one by one, first: cerver memory unshare projects")
			}
		}
		err = far.Share(name, on)
	}
	if err != nil {
		return err
	}
	if name == memsync.Projects {
		if on {
			fmt.Println("The notes of all your projects are now the same on every computer that runs cerver memory, new projects too.")
		} else {
			fmt.Println("New projects are no longer shared by themselves. The ones shared now stay shared.")
		}
		return nil
	}
	if on {
		fmt.Printf("%s: now the same on every computer that runs cerver memory.\n", memsync.Say(name))
	} else {
		fmt.Printf("%s: no longer shared. Every computer keeps its copy.\n", memsync.Say(name))
	}
	return nil
}

// poolMemory is the memory's own part of `cerver pool`: computers give power,
// memory is one for all of them.
func poolMemory() {
	fmt.Println()
	fmt.Println("MEMORY  (one for all your machines: any of them can do the same work)")
	var st memoryState
	if _, err := os.Stat(memoryServiceFile()); err != nil || readJSON(memoryDir("state.json"), &st) != nil {
		fmt.Println("  (not shared here — start it with `cerver memory install`)")
		return
	}
	projects, skills := 0, "skills not shared"
	for _, s := range localShares() {
		if s == memsync.Skills {
			skills = "your skills"
		} else if s != memsync.Projects {
			projects++
		}
	}
	state := "in step"
	if len(st.Problems) > 0 {
		state = "not in step: " + st.Problems[0]
	}
	fmt.Printf("  Notes of %d projects and %s · lives on %s · %s\n", projects, skills, st.Main, state)
}

func memoryServiceFile() string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home(), "Library", "LaunchAgents", memoryLabel+".plist")
	}
	return filepath.Join(updaterUnitDir(), memoryUnit)
}

func memoryInstall(args []string) error {
	fs := flag.NewFlagSet("memory install", flag.ContinueOnError)
	bin := fs.String("bin", cerverBin(), "The cerver program the service runs")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if memoryOwnIP() == "" {
		return fmt.Errorf("this computer is not on your Cerver network. Join first: sudo cerver net install")
	}
	log := memoryDir("memory.log")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		return err
	}
	var text string
	var cmds [][]string
	switch runtime.GOOS {
	case "darwin":
		text = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + memoryLabel + `</string>
	<key>ProgramArguments</key>
	<array><string>` + xmlEscape(*bin) + `</string><string>memory</string><string>run</string></array>
	<key>EnvironmentVariables</key>
	<dict><key>HOME</key><string>` + xmlEscape(home()) + `</string></dict>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><true/>
	<key>ThrottleInterval</key><integer>10</integer>
	<key>StandardOutPath</key><string>` + xmlEscape(log) + `</string>
	<key>StandardErrorPath</key><string>` + xmlEscape(log) + `</string>
</dict>
</plist>
`
		exec.Command("launchctl", "bootout", launchdDomain()+"/"+memoryLabel).Run()
		cmds = [][]string{{"launchctl", "bootstrap", launchdDomain(), memoryServiceFile()}}
	case "linux":
		text = "[Unit]\nDescription=Cerver memory (the same notes and skills on your computers)\n\n[Service]\nExecStart=\"" + *bin + "\" memory run\nRestart=always\nRestartSec=10\nStandardOutput=append:" + log + "\nStandardError=append:" + log + "\n\n[Install]\nWantedBy=default.target\n"
		cmds = [][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", "--now", memoryUnit}, {"systemctl", "--user", "restart", memoryUnit}}
	default:
		return fmt.Errorf("cerver memory runs on macOS and Linux for now")
	}
	if err := os.MkdirAll(filepath.Dir(memoryServiceFile()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(memoryServiceFile(), []byte(text), 0o644); err != nil {
		return err
	}
	for _, c := range cmds {
		var out []byte
		var err error
		for i := 0; i < 6; i++ { // launchd can still be letting go of the old one
			if out, err = exec.Command(c[0], c[1:]...).CombinedOutput(); err == nil {
				break
			}
			time.Sleep(time.Second)
		}
		if err != nil {
			return fmt.Errorf("%s: %v: %s", strings.Join(c, " "), err, strings.TrimSpace(string(out)))
		}
	}
	fmt.Println("This computer now keeps its memory in step with your others, also after restarts.")
	fmt.Println("See it: cerver memory   ·   Stop: cerver memory uninstall")
	return nil
}

func memoryUninstall() error {
	if runtime.GOOS == "darwin" {
		exec.Command("launchctl", "bootout", launchdDomain()+"/"+memoryLabel).Run()
	} else {
		exec.Command("systemctl", "--user", "disable", "--now", memoryUnit).Run()
	}
	if err := os.Remove(memoryServiceFile()); err != nil && !os.IsNotExist(err) {
		return err
	}
	fmt.Println("Stopped. This computer keeps its copy of the notes and skills.")
	return nil
}
