package memsync

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type pair struct {
	t     *testing.T
	a, b  *Store // a is the home
	h     *Remote
	base  Base
	homeA string
	homeB string
}

const proj = "notes:Code/p_1_x"

func setup(t *testing.T, share string) *pair {
	p := &pair{t: t, homeA: t.TempDir(), homeB: t.TempDir()}
	var err error
	if p.a, err = Open(p.homeA, share); err != nil {
		t.Fatal(err)
	}
	p.b, _ = Open(p.homeB, share)
	srv := httptest.NewUnstartedServer(nil)
	addr := srv.Listener.Addr().String()
	srv.Config.Handler = Handler(addr, func(string) (*Store, error) { return p.a, nil }, func() []string { return []string{share} },
		func(string, bool) error { return nil }, func(tok string) bool { return tok == "good" })
	srv.Start()
	t.Cleanup(srv.Close)
	p.h = NewRemote("", "good")
	p.h.Addr = addr
	return p
}
func (p *pair) put(s *Store, rel, text string, age time.Duration) {
	f := filepath.Join(s.Dir, rel)
	os.MkdirAll(filepath.Dir(f), 0o755)
	if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
		p.t.Fatal(err)
	}
	at := time.Now().Add(-age)
	os.Chtimes(f, at, at)
}
func (p *pair) get(s *Store, rel string) string {
	b, err := os.ReadFile(filepath.Join(s.Dir, rel))
	if err != nil {
		return "(none)"
	}
	return string(b)
}
func (p *pair) sync() Result {
	r, err := Sync(p.b, p.h, &p.base)
	if err != nil {
		p.t.Fatal(err)
	}
	if len(r.Problems) > 0 {
		p.t.Fatal(r.Problems)
	}
	return r
}
func (p *pair) both(rel, want string) {
	p.t.Helper()
	if a, b := p.get(p.a, rel), p.get(p.b, rel); a != want || b != want {
		p.t.Fatalf("%s: home %q, other %q, want %q", rel, a, b, want)
	}
}
func kept(s *Store, text string) bool {
	found := false
	filepath.Walk(s.History, func(f string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() {
			b, _ := os.ReadFile(f)
			found = found || string(b) == text
		}
		return nil
	})
	return found
}

func TestFirstTimeBothKeepEverything(t *testing.T) {
	p := setup(t, proj)
	p.put(p.a, "a.md", "from home", time.Hour)
	p.put(p.b, "b.md", "from laptop", time.Hour)
	p.put(p.a, Index, "- a\n- both\n", time.Hour)
	p.put(p.b, Index, "- both\n- b\n", 0)
	p.sync()
	p.both("a.md", "from home")
	p.both("b.md", "from laptop")
	p.both(Index, "- a\n- both\n- b\n")
	if r := p.sync(); r.Took+r.Gave+r.Joined+r.Removed != 0 {
		t.Fatalf("a second round must do nothing: %+v", r)
	}
}

func TestChangesAndDeletesTravel(t *testing.T) {
	p := setup(t, proj)
	p.put(p.b, "n.md", "1", time.Hour)
	p.put(p.b, "old.md", "x", time.Hour)
	p.sync()
	p.put(p.a, "n.md", "2", 0)
	os.Remove(filepath.Join(p.b.Dir, "old.md"))
	p.sync()
	p.both("n.md", "2")
	p.both("old.md", "(none)")
	if !kept(p.a, "x") {
		t.Fatal("a deleted note must stay in the history")
	}
}

func TestClashNewerWinsOlderIsKept(t *testing.T) {
	p := setup(t, proj)
	p.put(p.b, "n.md", "1", 3*time.Hour)
	p.sync()
	p.put(p.a, "n.md", "home", 2*time.Hour)
	p.put(p.b, "n.md", "laptop", time.Hour)
	p.sync()
	p.both("n.md", "laptop")
	if !kept(p.a, "home") {
		t.Fatal("the older text must stay in the history")
	}
}

func TestChangedBeatsDeleted(t *testing.T) {
	p := setup(t, proj)
	p.put(p.b, "n.md", "1", time.Hour)
	p.sync()
	os.Remove(filepath.Join(p.a.Dir, "n.md"))
	p.put(p.b, "n.md", "new facts", 0)
	p.sync()
	p.both("n.md", "new facts")
}

func TestALostFolderIsNotADelete(t *testing.T) {
	p := setup(t, proj)
	for _, n := range strings.Split("abcdefghij", "") {
		p.put(p.b, n+".md", n, time.Hour)
	}
	p.sync()
	os.RemoveAll(p.b.Dir)
	p.sync()
	p.both("c.md", "c")
	os.RemoveAll(p.a.Dir)
	p.sync()
	p.both("c.md", "c")
}

func TestIndexLines(t *testing.T) {
	if got := JoinLines("x\ny\n", "x\ny\na\n", "y\nb\n"); got != "y\na\nb\n" {
		t.Fatalf("%q", got)
	}
}

func TestOnlyOwnComputersAndNoWebPage(t *testing.T) {
	p := setup(t, proj)
	p.put(p.a, "a.md", "private", 0)
	try := func(change func(*http.Request)) int {
		r, _ := http.NewRequest("GET", "http://"+p.h.Addr+"/file?path=a.md&share="+proj, nil)
		r.Header.Set("Authorization", "Bearer good")
		r.Header.Set(mark, "1")
		change(r)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := try(func(*http.Request) {}); c != 200 {
		t.Fatal("own computer", c)
	}
	for why, f := range map[string]func(*http.Request){
		"stranger":                    func(r *http.Request) { r.Header.Set("Authorization", "Bearer other") },
		"nobody":                      func(r *http.Request) { r.Header.Del("Authorization") },
		"web page":                    func(r *http.Request) { r.Header.Del(mark) },
		"other name for this address": func(r *http.Request) { r.Host = "evil.example" },
	} {
		if c := try(f); c != 403 {
			t.Fatal(why, c)
		}
	}
}

func TestStaysInsideTheShare(t *testing.T) {
	p := setup(t, Skills)
	os.MkdirAll(p.a.Dir, 0o755)
	os.MkdirAll(filepath.Join(p.homeA, "Code"), 0o755)
	os.Symlink(filepath.Join(p.homeA, "Code"), filepath.Join(p.a.Dir, "linked"))
	for _, bad := range []string{"../x", "/etc/x", "a/../../x", "linked/x", ".env", "a/id.pem", "synced/x", ""} {
		if p.h.Write(Skills, bad, []byte("x"), File{}, "") == nil {
			t.Fatalf("%q must be refused", bad)
		}
	}
	if _, err := p.h.Manifest("notes:Code/other"); err == nil {
		t.Fatal("a share that is not switched on must be refused")
	}
}

func TestLinkedSkillOnlyWhereItsProjectIs(t *testing.T) {
	p := setup(t, Skills)
	for _, h := range []string{p.homeA, p.homeB} {
		os.MkdirAll(filepath.Join(h, "Code", "v", "skill"), 0o755)
	}
	os.WriteFile(filepath.Join(p.homeA, "Code", "v", "skill", "SKILL.md"), nil, 0o644)
	os.WriteFile(filepath.Join(p.homeB, "Code", "v", "skill", "SKILL.md"), nil, 0o644)
	os.MkdirAll(p.b.Dir, 0o755)
	os.Symlink(filepath.Join(p.homeB, "Code", "v", "skill"), filepath.Join(p.b.Dir, "video"))
	p.sync()
	if to, _ := os.Readlink(filepath.Join(p.a.Dir, "video")); to != filepath.Join(p.homeA, "Code", "v", "skill") {
		t.Fatal("link", to)
	}
}

func TestSameNameOnEveryComputer(t *testing.T) {
	s, err := NotesShare("/Users/a", "/Users/a/Code/p_1_x")
	if err != nil || s != proj {
		t.Fatal(s, err)
	}
	if d, _ := ShareDir("/home/b", s); d != "/home/b/.claude/projects/-home-b-Code-p-1-x/memory" {
		t.Fatal(d)
	}
	if _, err := NotesShare("/Users/a", "/etc"); err == nil {
		t.Fatal("outside the home folder")
	}
	if _, err := ShareDir("/Users/a", "notes:../b"); err == nil {
		t.Fatal("outside the home folder")
	}
}
