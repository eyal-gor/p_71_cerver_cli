// Package memsync keeps what agents know the same on every computer of one
// account: the notes of a project and the personal skills. Computers give
// power; memory has one home, the network's main computer. The others bring
// their changes there and take what is new. Nothing is stored in Cerver's cloud.
package memsync

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// A share is "skills", or "notes:<folder under the home folder>".
const (
	Skills      = "skills"
	Projects    = "projects" // every project that has notes, on any of the computers
	notesPrefix = "notes:"
	MaxFile     = 5 << 20
	Index       = "MEMORY.md" // one line for each note; two computers may both add lines
)

var notLetters = regexp.MustCompile(`[^A-Za-z0-9]`)

// NotesShare names the notes of a project folder, the same on every computer.
func NotesShare(home, folder string) (string, error) {
	abs, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(home, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is not inside your home folder", folder)
	}
	return notesPrefix + filepath.ToSlash(rel), nil
}

// Folders macOS guards: only looking inside them makes it ask the person.
var guarded = []string{"Desktop", "Documents", "Downloads", "Library", "Movies", "Music", "Pictures", "Public", "Applications"}

// FindNotes lists the projects on this computer that have notes: the home
// folder, and folders one or two levels under it.
func FindNotes(home string) []string {
	var out []string
	taken := map[string]bool{}
	look := func(folder string) {
		share, err := NotesShare(home, folder)
		if err != nil {
			return
		}
		dir, err := ShareDir(home, share)
		if err != nil || taken[dir] {
			return
		}
		if notes, _ := filepath.Glob(filepath.Join(dir, "*.md")); len(notes) > 0 {
			taken[dir] = true
			out = append(out, share)
		}
	}
	under := func(dir string) (found []string) {
		list, _ := os.ReadDir(dir)
		for _, d := range list {
			if d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
				found = append(found, filepath.Join(dir, d.Name()))
			}
		}
		return
	}
	look(home)
	for _, top := range under(home) {
		if slices.Contains(guarded, filepath.Base(top)) {
			continue
		}
		look(top)
		for _, p := range under(top) {
			look(p)
		}
	}
	return out
}

// ShareDir is where this computer keeps a share. Claude Code names a project's
// folder after its full path, so each computer works out its own.
func ShareDir(home, share string) (string, error) {
	if share == Skills {
		return filepath.Join(home, ".claude", "skills"), nil
	}
	rel, ok := strings.CutPrefix(share, notesPrefix)
	if !ok || rel == "" || path.Clean("/"+rel) != "/"+rel && rel != "." {
		return "", fmt.Errorf("unknown share %q", share)
	}
	name := notLetters.ReplaceAllString(filepath.Join(home, filepath.FromSlash(rel)), "-")
	return filepath.Join(home, ".claude", "projects", name, "memory"), nil
}

// Say is a share in a person's words.
func Say(share string) string {
	if share == Skills {
		return "Skills"
	}
	if share == notesPrefix+"." {
		return "Notes of your home folder"
	}
	return "Notes of ~/" + strings.TrimPrefix(share, notesPrefix)
}

type File struct {
	Sha  string `json:"sha"`
	Time int64  `json:"time"`
	Exec bool   `json:"exec,omitempty"`
}

type Manifest struct {
	Files map[string]File `json:"files"`
	// A skill that is only a link to a project folder: name → folder under home.
	Links map[string]string `json:"links,omitempty"`
}

// Never carried: what tools make again, what Claude syncs itself, and anything that looks like a key.
func carried(rel string) bool {
	for _, p := range strings.Split(rel, "/") {
		switch p {
		case "", ".", "..", ".DS_Store", ".git", ".trash", "node_modules", "__pycache__", ".venv", "synced":
			return false
		}
		low := strings.ToLower(p)
		if strings.HasPrefix(low, ".env") || strings.HasSuffix(low, ".pem") || strings.HasSuffix(low, ".key") || strings.HasPrefix(low, ".cerver-tmp") {
			return false
		}
	}
	return true
}

// Store reads and writes one share on this computer.
type Store struct {
	Home, Share, Dir string
	History          string
	mu               sync.Mutex
	seen             map[string]seen
}
type seen struct {
	size int64
	time time.Time
	sha  string
}

func Open(home, share string) (*Store, error) {
	dir, err := ShareDir(home, share)
	if err != nil {
		return nil, err
	}
	return &Store{Home: home, Share: share, Dir: dir, seen: map[string]seen{},
		History: filepath.Join(home, ".cerver", "memory", "history", notLetters.ReplaceAllString(share, "-"))}, nil
}

func Sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func (s *Store) Manifest() (Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := Manifest{Files: map[string]File{}, Links: map[string]string{}}
	err := filepath.WalkDir(s.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if p == s.Dir {
			return nil
		}
		r, _ := filepath.Rel(s.Dir, p)
		rel := filepath.ToSlash(r)
		if !carried(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if s.Share == Skills && !strings.Contains(rel, "/") {
				if to := s.linkTarget(p); to != "" {
					m.Links[rel] = to
				}
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil // gone since the listing
		}
		if info.Size() > MaxFile {
			return nil
		}
		was, ok := s.seen[rel]
		if !ok || was.size != info.Size() || !was.time.Equal(info.ModTime()) {
			b, err := os.ReadFile(p)
			if err != nil {
				return err // unreadable is not the same as deleted
			}
			was = seen{info.Size(), info.ModTime(), Sum(b)}
			s.seen[rel] = was
		}
		m.Files[rel] = File{Sha: was.sha, Time: info.ModTime().Unix(), Exec: info.Mode()&0o100 != 0}
		return nil
	})
	return m, err
}

func (s *Store) linkTarget(p string) string {
	to, err := os.Readlink(p)
	if err != nil {
		return ""
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(p), to)
	}
	rel, err := filepath.Rel(s.Home, to)
	if err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}
	return filepath.ToSlash(rel)
}

// Link makes the same link here when its folder exists here and the name is free.
func (s *Store) Link(name, to string) bool {
	if s.Share != Skills || !carried(name) || strings.ContainsAny(name, `/\`) || path.Clean("/"+to) != "/"+to {
		return false
	}
	target := filepath.Join(s.Home, filepath.FromSlash(to))
	if _, err := os.Stat(filepath.Join(target, "SKILL.md")); err != nil {
		return false
	}
	at := filepath.Join(s.Dir, name)
	if _, err := os.Lstat(at); err == nil {
		return false
	}
	return os.MkdirAll(s.Dir, 0o755) == nil && os.Symlink(target, at) == nil
}

// at checks a path from another computer: inside the share, and not through a link.
func (s *Store) at(rel string) (string, error) {
	if path.Clean("/"+rel) != "/"+rel || strings.Contains(rel, `\`) || !carried(rel) {
		return "", fmt.Errorf("not a path in this share: %q", rel)
	}
	p := s.Dir
	for _, part := range strings.Split(rel, "/") {
		p = filepath.Join(p, part)
		if i, err := os.Lstat(p); err == nil && i.Mode()&fs.ModeSymlink != 0 {
			return "", fmt.Errorf("%s is a link here", rel)
		}
	}
	return p, nil
}

func (s *Store) Read(rel string) ([]byte, error) {
	p, err := s.at(rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

// ErrChanged: the file is not the one the caller looked at; look again.
var ErrChanged = fmt.Errorf("changed meanwhile")

func (s *Store) sha(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return Sum(b)
}

// Write replaces a file only when it still is what the caller saw (was, or ""
// for no file). The old one goes to the history.
func (s *Store) Write(rel string, b []byte, f File, was string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.at(rel)
	if err != nil {
		return err
	}
	if len(b) > MaxFile {
		return fmt.Errorf("%s is too big", rel)
	}
	if s.sha(p) != was {
		return ErrChanged
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := s.keep(rel, p); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if f.Exec {
		mode = 0o755
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".cerver-tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	os.Chmod(tmp.Name(), mode)
	if f.Time > 0 {
		os.Chtimes(tmp.Name(), time.Now(), time.Unix(f.Time, 0))
	}
	delete(s.seen, rel)
	return os.Rename(tmp.Name(), p)
}

func (s *Store) Delete(rel, was string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.at(rel)
	if err != nil {
		return err
	}
	if s.sha(p) != was {
		return ErrChanged
	}
	if err := s.keep(rel, p); err != nil {
		return err
	}
	delete(s.seen, rel)
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	for d := filepath.Dir(p); d != s.Dir && os.Remove(d) == nil; d = filepath.Dir(d) {
	} // folders that are now empty
	return nil
}

// keep puts a copy in the history before a file is replaced or removed.
func (s *Store) keep(rel, p string) error {
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Keep(rel, b)
}

func (s *Store) Keep(rel string, b []byte) error {
	to := filepath.Join(s.History, filepath.FromSlash(rel)+"."+time.Now().Format("20060102-150405")+"-"+Sum(b)[:8])
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o600)
}

func sorted[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
