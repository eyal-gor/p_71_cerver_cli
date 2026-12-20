package cervernet

// Focus on the phone: the same rules as on a Mac (internal/focus), chosen for
// this phone in the Mac app or with `cerver addons <phone> focus …`. A Mac
// writes the blocked sites into /etc/hosts; the phone has no such file, so its
// name server (dns.go) answers them with "nowhere" (0.0.0.0) instead. Every
// lookup on the phone goes through that name server while Cerver is on.
//
// On a phone, apps use many names under a site (i.instagram.com,
// graph.facebook.com, …), so a blocked site also blocks every name under it.

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/eyal-gor/p_71_cerver_cli/internal/focus"
)

var (
	focusMu  sync.RWMutex
	focusSet focus.Settings
)

// setFocus takes the Focus settings handed out at check-in (empty: no change).
func setFocus(raw json.RawMessage) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return
	}
	var f focus.Settings
	if json.Unmarshal(raw, &f) != nil {
		return
	}
	focusMu.Lock()
	focusSet = f
	focusMu.Unlock()
}

func currentFocus() focus.Settings {
	focusMu.RLock()
	defer focusMu.RUnlock()
	return focusSet
}

// focusBlocks: is this name (or a site it belongs to) blocked right now?
func focusBlocks(name string, now time.Time) bool {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	for _, d := range currentFocus().Blocked(now) {
		if name == d || strings.HasSuffix(name, "."+d) {
			return true
		}
	}
	return false
}

// focusApplied: Focus as in effect here, in the shape the Mac app reads.
func focusApplied(now time.Time) map[string]any {
	f := currentFocus()
	rules := []map[string]any{}
	blocking := false
	for _, r := range f.List() {
		on := focus.On(r, now)
		blocking = blocking || on
		sites := r.Sites
		if sites == nil {
			sites = []string{}
		}
		rules = append(rules, map[string]any{"name": r.Name, "policy": r.Policy, "sites": sites, "schedule": r.Schedule, "on": on})
	}
	sites := f.Sites
	if sites == nil {
		sites = []string{}
	}
	policy := f.Policy
	if policy == "" {
		policy = "off"
	}
	return map[string]any{"policy": policy, "sites": sites, "blocking": blocking, "until": f.Until, "rules": rules}
}
