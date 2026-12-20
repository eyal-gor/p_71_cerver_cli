// Package focus is Cerver's Focus add-on logic, shared by the computers
// (cmd: written into /etc/hosts) and the Android app (mobile/cervernet:
// answered by the phone's own name server): which sites, and when.
package focus

import (
	"sort"
	"strings"
	"time"
)

// Site groups people pick by name; anything else is taken as a domain.
var Groups = map[string][]string{
	"facebook":  {"facebook.com", "www.facebook.com", "m.facebook.com", "web.facebook.com", "fb.com"},
	"instagram": {"instagram.com", "www.instagram.com"},
	"youtube":   {"youtube.com", "www.youtube.com", "m.youtube.com", "youtu.be"},
	"x":         {"x.com", "www.x.com", "twitter.com", "www.twitter.com", "mobile.twitter.com"},
	"tiktok":    {"tiktok.com", "www.tiktok.com"},
	"reddit":    {"reddit.com", "www.reddit.com", "old.reddit.com"},
	"netflix":   {"netflix.com", "www.netflix.com"},
	"linkedin":  {"linkedin.com", "www.linkedin.com"},
}

type Hours struct {
	From int   `json:"from"`
	To   int   `json:"to"`
	Days []int `json:"days"` // 0 = Sunday … 6 = Saturday
}

// One time of day in a schedule: from At (HH:MM) on, block or not.
type SchedEntry struct {
	At    string `json:"at"`
	Block bool   `json:"block"`
}

// Settings is one rule (sites + when). A computer can have several
// (Rules); the old single-rule form (no Rules) still works.
//
//	policy "schedule": Schedule says, every day (or on Days), from which
//	time on the sites are blocked or open, e.g. 08:00 block, 08:55 open, …
//	Before the first entry of the day, the day before's last entry holds.
type Settings struct {
	Name     string       `json:"name,omitempty"`
	Sites    []string     `json:"sites"`
	Policy   string       `json:"policy"`
	Until    int64        `json:"until,omitempty"`
	Hours    *Hours       `json:"hours,omitempty"`
	Schedule []SchedEntry `json:"schedule,omitempty"`
	Days     []int        `json:"days,omitempty"` // schedule days, 0 = Sunday; none = every day
	Rules    []Settings   `json:"rules,omitempty"`
}

// List: the computer's Focus rules, each with defaults filled in.
func (f Settings) List() []Settings {
	list := f.Rules
	if len(list) == 0 {
		list = []Settings{f}
	}
	out := make([]Settings, 0, len(list))
	for _, r := range list {
		if r.Policy == "" {
			r.Policy = "off"
		}
		if r.Hours == nil {
			r.Hours = &Hours{From: 9, To: 18, Days: []int{1, 2, 3, 4, 5}}
		}
		out = append(out, r)
	}
	return out
}

// ScheduleOn: what the schedule says at now.
func ScheduleOn(entries []SchedEntry, days []int, now time.Time) bool {
	if len(days) > 0 {
		ok := false
		for _, d := range days {
			ok = ok || d == int(now.Weekday())
		}
		if !ok {
			return false
		}
	}
	list := append([]SchedEntry(nil), entries...)
	sort.Slice(list, func(i, j int) bool { return list[i].At < list[j].At })
	if len(list) == 0 {
		return false
	}
	hm := now.Format("15:04")
	on := list[len(list)-1].Block // before today's first entry: yesterday's last
	for _, e := range list {
		if e.At <= hm {
			on = e.Block
		}
	}
	return on
}

// On: does the schedule block right now?
func On(f Settings, now time.Time) bool {
	if len(f.Sites) == 0 {
		return false
	}
	switch f.Policy {
	case "always":
		return true
	case "until":
		return now.Unix() < f.Until
	case "schedule":
		return ScheduleOn(f.Schedule, f.Days, now)
	case "work_hours":
		h := f.Hours
		day := false
		for _, d := range h.Days {
			if d == int(now.Weekday()) {
				day = true
			}
		}
		return day && now.Hour() >= h.From && now.Hour() < h.To
	}
	return false
}

// ValidDomain keeps only plain host names: the block can only ever send a
// name to nowhere, never somewhere else.
func ValidDomain(d string) bool {
	if len(d) < 3 || len(d) > 253 || !strings.Contains(d, ".") || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") {
		return false
	}
	for _, r := range d {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

func Domains(sites []string) []string {
	set := map[string]bool{}
	for _, s := range sites {
		s = strings.ToLower(strings.TrimSpace(s))
		if g, ok := Groups[s]; ok {
			for _, d := range g {
				set[d] = true
			}
			continue
		}
		s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
		s = strings.SplitN(s, "/", 2)[0]
		if ValidDomain(s) {
			set[s] = true
			if !strings.HasPrefix(s, "www.") {
				set["www."+s] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// Blocked: the domains blocked right now by any rule.
func (f Settings) Blocked(now time.Time) []string {
	var sites []string
	for _, r := range f.List() {
		if On(r, now) {
			sites = append(sites, r.Sites...)
		}
	}
	return Domains(sites)
}
