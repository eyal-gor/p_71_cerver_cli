package memsync

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A rented computer, played by a shell in an empty home folder.
func rented(t *testing.T) (Shell, string, *[]string) {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("no openssl")
	}
	home, _ := filepath.EvalSymlinks(t.TempDir())
	var sent []string
	return func(script string) (string, error) {
		sent = append(sent, script)
		c := exec.Command("/bin/sh", "-c", script)
		c.Dir, c.Env = home, []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
		out, err := c.Output()
		return string(out), err
	}, filepath.Join(home, ".claude", "projects", notLetters.ReplaceAllString(home, "-"), "memory"), &sent
}

func TestCarryAndFetch(t *testing.T) {
	p := setup(t, "notes:Code/shop")
	p.put(p.b, "MEMORY.md", "- one\n", time.Hour)
	p.put(p.b, "one.md", "first", time.Hour)
	p.put(p.b, "gone.md", "stays home", time.Hour)
	p.put(p.b, "secret.key", "k", time.Hour)
	p.put(p.b, "big.md", strings.Repeat("0123456789abcdef", 20000)+time.Now().String(), time.Hour)
	sh, dir, sent := rented(t)
	c, err := Carry(p.b, sh)
	if err != nil {
		t.Fatal(err)
	}
	at := func(f string) string { b, _ := os.ReadFile(filepath.Join(dir, f)); return string(b) }
	if at("one.md") != "first" || at("secret.key") != "" || c.Files != 4 {
		t.Fatalf("there: %q, key %q, %d files", at("one.md"), at("secret.key"), c.Files)
	}
	for _, s := range *sent {
		if strings.Contains(s, "first") || strings.Contains(s, "stays home") {
			t.Fatal("notes went in the clear")
		}
	}
	// The agent learns something; meanwhile a line is added here.
	os.WriteFile(filepath.Join(dir, "two.md"), []byte("learned"), 0o600)
	os.WriteFile(filepath.Join(dir, "one.md"), []byte("corrected"), 0o600)
	os.WriteFile(filepath.Join(dir, "MEMORY.md"), []byte("- one\n- two\n"), 0o600)
	os.Remove(filepath.Join(dir, "gone.md"))
	os.Symlink("/etc/passwd", filepath.Join(dir, "link.md"))
	p.put(p.b, "MEMORY.md", "- one\n- mine\n", 0)
	r, err := c.Fetch()
	if err != nil || len(r.Problems) > 0 {
		t.Fatal(err, r.Problems)
	}
	for f, want := range map[string]string{"two.md": "learned", "one.md": "corrected", "gone.md": "stays home", "link.md": "(none)"} {
		if got := p.get(p.b, f); got != want {
			t.Errorf("%s here: %q, want %q", f, got, want)
		}
	}
	if m := p.get(p.b, "MEMORY.md"); !strings.Contains(m, "- two") || !strings.Contains(m, "- mine") {
		t.Errorf("index: %q", m)
	}
	if !kept(p.b, "first") {
		t.Error("the corrected note's old text is not in the history")
	}
	// A second round while the job goes on: only what is new.
	os.WriteFile(filepath.Join(dir, "two.md"), []byte("learned more"), 0o600)
	if r, err := c.Fetch(); err != nil || strings.Join(r.Came, " ") != "two.md" || p.get(p.b, "two.md") != "learned more" || p.get(p.b, "gone.md") != "stays home" {
		t.Errorf("second round: %v %v", r, err)
	}
	if m := p.get(p.b, "MEMORY.md"); !strings.Contains(m, "- two") || !strings.Contains(m, "- mine") {
		t.Errorf("index after the second round: %q", m)
	}
	if err := c.Wipe(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("the notes are still there")
	}
}

func TestSealedNotesCannotBeChanged(t *testing.T) {
	key := make([]byte, 64)
	b, _ := seal(key, []byte("notes"))
	if p, err := open(key, b); err != nil || string(p) != "notes" {
		t.Fatal(p, err)
	}
	b[len(b)-1] ^= 1
	if _, err := open(key, b); err == nil {
		t.Fatal("a changed parcel was opened")
	}
}

func TestNotesWithSecretsStayHome(t *testing.T) {
	x := strings.Repeat("a1B2", 8)
	for _, bad := range []string{"-----BEGIN RSA PRIVATE " + "KEY-----", "use sk-" + x, "ghp_" + x, "postgres://me:" + "hunter22@db/x", "Password: hunter2", "the API key is `" + x + "`", "token = " + x} {
		if !hasSecret([]byte(bad)) {
			t.Errorf("not seen: %q", bad)
		}
	}
	for _, ok := range []string{"The token lives in the keychain.", "Password: ask the owner", "Uses an API key from the vault", "task-management-for-small-teams-2026"} {
		if hasSecret([]byte(ok)) {
			t.Errorf("held for nothing: %q", ok)
		}
	}
	p := setup(t, "notes:Code/shop")
	p.put(p.b, "MEMORY.md", "- one", 0)
	p.put(p.b, "login.md", "ghp_"+x, 0)
	sh, dir, _ := rented(t)
	c, err := Carry(p.b, sh)
	if err != nil || len(c.Held) != 1 || c.Held[0] != "login.md" {
		t.Fatal(c, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "login.md")); err == nil {
		t.Error("a note with a key was sent")
	}
	if _, err := c.Fetch(); err != nil || !strings.HasPrefix(p.get(p.b, "login.md"), "ghp_") {
		t.Error("the note at home changed", err)
	}
}
