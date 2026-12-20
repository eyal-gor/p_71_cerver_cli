package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/eyal-gor/p_71_cerver_cli/internal/focus"
)

// Add-ons → Focus: block distracting sites (Facebook, Instagram, YouTube, …)
// on this whole computer, by a schedule you choose.
//
// The choice lives in ~/.cerver/addons.json under "focus":
//
//   {"sites": ["facebook", "youtube", "news.ycombinator.com"],
//    "policy": "always" | "work_hours" | "until" | "off",
//    "until": 1795400000,              // policy "until": blocked until then
//    "hours": {"from": 9, "to": 18, "days": [1,2,3,4,5]}}   // work_hours
//
// The Cerver network service (root, already running) reads it every few
// seconds and writes the blocked names into a marked block of /etc/hosts,
// so changing it needs no password. Apps that bypass the system resolver
// (a browser's own "secure DNS") may need that setting off.

const (
	focusBegin = "# >>> cerver focus (managed; edits here are replaced) >>>"
	focusEnd   = "# <<< cerver focus <<<"
)

// The Focus logic itself lives in internal/focus (the phone app uses it too).
type (
	focusHours    = focus.Hours
	schedEntry    = focus.SchedEntry
	focusSettings = focus.Settings
)

var focusGroups = focus.Groups

func scheduleOn(e []schedEntry, days []int, now time.Time) bool {
	return focus.ScheduleOn(e, days, now)
}
func focusOn(f focusSettings, now time.Time) bool { return focus.On(f, now) }
func validDomain(d string) bool                   { return focus.ValidDomain(d) }
func focusDomains(sites []string) []string        { return focus.Domains(sites) }

type FocusStatus struct {
	Blocking bool         `json:"blocking"` // in /etc/hosts right now
	Want     bool         `json:"want"`     // what the schedule says now
	Policy   string       `json:"policy"`
	Sites    []string     `json:"sites"`
	Until    int64        `json:"until,omitempty"`
	Hours    *focusHours  `json:"hours,omitempty"`
	Rules    []RuleStatus `json:"rules"`
}

// RuleStatus: one Focus rule as applied here, and whether it blocks now.
type RuleStatus struct {
	Name     string       `json:"name,omitempty"`
	Policy   string       `json:"policy"`
	Sites    []string     `json:"sites"`
	Schedule []schedEntry `json:"schedule,omitempty"`
	On       bool         `json:"on"`
}

func loadFocus() focusSettings {
	var all struct {
		Focus focusSettings `json:"focus"`
	}
	if b, err := os.ReadFile(addonsFile()); err == nil {
		_ = json.Unmarshal(b, &all)
	}
	f := all.Focus
	if f.Policy == "" {
		f.Policy = "off"
	}
	if f.Hours == nil {
		f.Hours = &focusHours{From: 9, To: 18, Days: []int{1, 2, 3, 4, 5}}
	}
	return f
}

func focusBlock(domains []string) string {
	if len(domains) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(focusBegin + "\n")
	for _, d := range domains {
		b.WriteString("0.0.0.0\t" + d + "\n")
		b.WriteString("::\t" + d + "\n")
	}
	b.WriteString(focusEnd + "\n")
	return b.String()
}

func replaceFocusBlock(text, block string) string {
	if i := strings.Index(text, focusBegin); i >= 0 {
		if j := strings.Index(text[i:], focusEnd); j >= 0 {
			end := i + j + len(focusEnd)
			if end < len(text) && text[end] == '\n' {
				end++
			}
			text = text[:i] + text[end:]
		}
	}
	if block == "" {
		return text
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text + block
}

const hostsPath = "/etc/hosts"

// applyFocus brings /etc/hosts in line with the schedule (root only; the
// network service calls it every few seconds). Writes only on a change.
func applyFocus() {
	if os.Geteuid() != 0 {
		return
	}
	f := loadFocus()
	var sites []string
	for _, r := range f.List() {
		if focusOn(r, time.Now()) {
			sites = append(sites, r.Sites...)
		}
	}
	block := focusBlock(focusDomains(sites))
	old, err := os.ReadFile(hostsPath)
	if err != nil {
		return
	}
	next := replaceFocusBlock(string(old), block)
	if next == string(old) {
		return
	}
	tmp := hostsPath + ".cerver-focus-tmp"
	if os.WriteFile(tmp, []byte(next), 0o644) != nil || os.Rename(tmp, hostsPath) != nil {
		return
	}
	_ = exec.Command("/usr/bin/dscacheutil", "-flushcache").Run()
	_ = exec.Command("/usr/bin/killall", "-HUP", "mDNSResponder").Run()
}

func focusStatus() FocusStatus {
	f := loadFocus()
	b, _ := os.ReadFile(hostsPath)
	sites := f.Sites
	if sites == nil {
		sites = []string{}
	}
	want := false
	rules := []RuleStatus{}
	for _, r := range f.List() {
		on := focusOn(r, time.Now())
		want = want || on
		rs := r.Sites
		if rs == nil {
			rs = []string{}
		}
		rules = append(rules, RuleStatus{Name: r.Name, Policy: r.Policy, Sites: rs, Schedule: r.Schedule, On: on})
	}
	return FocusStatus{
		Rules:    rules,
		Blocking: strings.Contains(string(b), focusBegin),
		Want:     want,
		Policy:   f.Policy,
		Sites:    sites,
		Until:    f.Until,
		Hours:    f.Hours,
	}
}

// ── Add-ons chosen from the app for this device (any computer on the network)

var lastRemoteAddons string

// remoteAddons applies the add-ons the owner chose for this device in the
// app (handed out by the gateway at check-in). Only a change is applied; with
// none chosen remotely, the local settings stay as they are.
func remoteAddons(raw json.RawMessage) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s == lastRemoteAddons || os.Geteuid() != 0 {
		return
	}
	var want struct {
		Level string          `json:"level"`
		Focus json.RawMessage `json:"focus"`
	}
	if json.Unmarshal(raw, &want) != nil {
		return
	}
	// Focus: into the settings file; applyFocus (every few seconds) does the rest.
	f := addonsFile()
	all := map[string]any{}
	if b, err := os.ReadFile(f); err == nil {
		_ = json.Unmarshal(b, &all)
	}
	if len(want.Focus) > 0 {
		var fo any
		if json.Unmarshal(want.Focus, &fo) == nil {
			all["focus"] = fo
		}
	}
	if b, err := json.Marshal(all); err == nil {
		_ = os.WriteFile(f, b, 0o644)
	}
	// Safety DNS: only when it differs from what's in effect.
	if want.Level != "" && getAddons().Level != want.Level {
		if err := setAddons(want.Level); err != nil {
			fmt.Printf("Couldn't apply add-ons (%s): %v\n", want.Level, err)
			return // try again at the next check-in
		}
	}
	applyFocus()
	lastRemoteAddons = s
}

// addonsApplied: what's in effect here, for the owner's app.
func addonsApplied() json.RawMessage {
	st := getAddons()
	b, _ := json.Marshal(map[string]any{
		"level": st.Level, "dns": st.DNS,
		"focus": map[string]any{"policy": st.Focus.Policy, "sites": st.Focus.Sites, "blocking": st.Focus.Blocking, "until": st.Focus.Until, "rules": st.Focus.Rules},
		"exit":  exitApplied(),
		"at":    time.Now().Unix(),
	})
	return b
}
