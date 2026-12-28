package memsync

import (
	"errors"
	"strings"
)

// Home is where the memory lives, seen from another computer.
type Home interface {
	Manifest(share string) (Manifest, error)
	Read(share, rel string) ([]byte, error)
	Write(share, rel string, b []byte, f File, was string) error
	Delete(share, rel, was string) error
	Link(share, name, to string) error
}

// Base is what this computer and the home last agreed on, for one share.
// Without it a missing file could mean "deleted" or "never had it".
type Base struct {
	Files map[string]string `json:"files"`
	Index string            `json:"index"` // the text of MEMORY.md then, to join two lists
}

type Result struct {
	Took, Gave, Joined, Removed int
	Came                        []string // files that changed here
	Problems                    []string
}

// tooMany: a folder that suddenly is nearly empty was lost, not tidied up.
func tooMany(gone, had int) bool { return gone > 5 && gone*2 > had }

// Sync makes one share the same here and at home. On a clash the newer file
// wins and the other stays in the history; the index keeps the lines of both.
func Sync(s *Store, h Home, base *Base) (Result, error) {
	var r Result
	if base.Files == nil {
		base.Files = map[string]string{}
	}
	here, err := s.Manifest()
	if err != nil {
		return r, err
	}
	there, err := h.Manifest(s.Share)
	if err != nil {
		return r, err
	}
	goneHere, goneThere := 0, 0
	for p := range base.Files {
		if _, ok := here.Files[p]; !ok {
			goneHere++
		}
		if _, ok := there.Files[p]; !ok {
			goneThere++
		}
	}
	lostHere, lostThere := tooMany(goneHere, len(base.Files)), tooMany(goneThere, len(base.Files))

	all := map[string]bool{}
	for p := range here.Files {
		all[p] = true
	}
	for p := range there.Files {
		all[p] = true
	}
	for p := range base.Files {
		all[p] = true
	}
	fail := func(p string, err error) {
		if !errors.Is(err, ErrChanged) { // changed while we worked: the next round sees it
			r.Problems = append(r.Problems, p+": "+err.Error())
		}
	}
	agree := func(p, sha string, text []byte) {
		if sha == "" {
			delete(base.Files, p)
		} else {
			base.Files[p] = sha
		}
		if p == Index {
			base.Index = string(text)
		}
	}
	for _, p := range sorted(all) {
		l, t, b := here.Files[p], there.Files[p], base.Files[p]
		take := func() {
			text, err := h.Read(s.Share, p)
			if err == nil && Sum(text) != t.Sha {
				err = ErrChanged
			}
			if err == nil {
				err = s.Write(p, text, t, l.Sha)
			}
			if err != nil {
				fail(p, err)
				return
			}
			agree(p, t.Sha, text)
			r.Took++
			r.Came = append(r.Came, p)
		}
		give := func() {
			text, err := s.Read(p)
			if err == nil && Sum(text) != l.Sha {
				err = ErrChanged
			}
			if err == nil {
				err = h.Write(s.Share, p, text, l, t.Sha)
			}
			if err != nil {
				fail(p, err)
				return
			}
			agree(p, l.Sha, text)
			r.Gave++
		}
		switch {
		case l.Sha == t.Sha:
			if b != l.Sha {
				text, _ := s.Read(p)
				agree(p, l.Sha, text)
			}
		case t.Sha == "" && b == l.Sha && !lostThere: // removed at home
			if err := s.Delete(p, l.Sha); err != nil {
				fail(p, err)
				continue
			}
			agree(p, "", nil)
			r.Removed++
		case l.Sha == "" && b == t.Sha && !lostHere: // removed here
			if err := h.Delete(s.Share, p, t.Sha); err != nil {
				fail(p, err)
				continue
			}
			agree(p, "", nil)
			r.Removed++
		case l.Sha == "":
			take()
		case t.Sha == "":
			give()
		case b == l.Sha:
			take()
		case b == t.Sha:
			give()
		case p == Index:
			mine, err1 := s.Read(p)
			theirs, err2 := h.Read(s.Share, p)
			if err := errors.Join(err1, err2); err != nil {
				fail(p, err)
				continue
			}
			text := []byte(JoinLines(base.Index, string(theirs), string(mine)))
			f := File{Sha: Sum(text), Time: max(l.Time, t.Time)}
			if err := h.Write(s.Share, p, text, f, t.Sha); err != nil {
				fail(p, err)
				continue
			}
			if err := s.Write(p, text, f, l.Sha); err != nil {
				fail(p, err)
				continue
			}
			agree(p, f.Sha, text)
			r.Joined++
			r.Came = append(r.Came, p)
		case l.Time > t.Time:
			give() // the home keeps its old one in the history
		default:
			take() // Write keeps ours
		}
	}
	for name, to := range there.Links {
		if _, ok := here.Links[name]; !ok && s.Link(name, to) {
			r.Took++
		}
	}
	for name, to := range here.Links {
		if _, ok := there.Links[name]; !ok {
			_ = h.Link(s.Share, name, to) // only when its folder is there too
		}
	}
	return r, nil
}

// JoinLines joins two lists that grew from the same one: a line that one side
// added stays, a line that one side took out goes.
func JoinLines(base, a, b string) string {
	set := func(t string) map[string]bool {
		m := map[string]bool{}
		for _, l := range strings.Split(t, "\n") {
			m[strings.TrimSpace(l)] = true
		}
		return m
	}
	was, inA, inB := set(base), set(a), set(b)
	var out []string
	for _, l := range strings.Split(strings.TrimRight(a, "\n"), "\n") {
		if k := strings.TrimSpace(l); k == "" || inB[k] || !was[k] {
			out = append(out, l)
		}
	}
	for _, l := range strings.Split(strings.TrimRight(b, "\n"), "\n") {
		if k := strings.TrimSpace(l); k != "" && !inA[k] && !was[k] {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n") + "\n"
}
