package wgnet

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostName(t *testing.T) {
	for in, want := range map[string]string{
		"Eyal's MacBook Pro": "eyals-macbook-pro",
		"mac-mini":           "mac-mini",
		"  e2b_cloud  ":      "e2b-cloud",
		"!!!":                "",
	} {
		if got := HostName(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestHostsBlockKeepsTheRestOfTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	orig := "127.0.0.1\tlocalhost\n::1\tlocalhost\n"
	os.WriteFile(path, []byte(orig), 0644)

	b := HostsBlock(map[string]string{"100.96.0.10": "Mac Mini", "100.96.0.2": "MacBook", "100.96.0.3": "macbook"})
	if err := WriteHosts(path, b); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	s := string(got)
	if !strings.HasPrefix(s, orig) {
		t.Fatalf("lost the original lines:\n%s", s)
	}
	if !strings.Contains(s, "100.96.0.2\tmacbook macbook.cerver\n") || strings.Contains(s, "100.96.0.3") {
		t.Fatalf("duplicate name should go to the lowest address only:\n%s", s)
	}
	if !strings.Contains(s, "100.96.0.10\tmac-mini mac-mini.cerver\n") {
		t.Fatalf("missing mac-mini:\n%s", s)
	}

	// Rewrite replaces, never stacks; removing restores the original exactly.
	WriteHosts(path, HostsBlock(map[string]string{"100.96.0.2": "macbook"}))
	got, _ = os.ReadFile(path)
	if strings.Count(string(got), hostsBegin) != 1 || strings.Contains(string(got), "mac-mini") {
		t.Fatalf("block stacked or stale:\n%s", got)
	}
	WriteHosts(path, "")
	got, _ = os.ReadFile(path)
	if string(got) != orig {
		t.Fatalf("not restored:\n%q", got)
	}
}

// Windows hosts files use CRLF: keep it, and never leave blank lines behind.
func TestHostsBlockCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	orig := "# Copyright (c) Microsoft Corp.\r\n127.0.0.1 localhost\r\n"
	os.WriteFile(path, []byte(orig), 0644)
	for i := 0; i < 3; i++ {
		if err := WriteHosts(path, HostsBlock(map[string]string{"100.96.0.2": fmt.Sprint("pc", i)})); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := os.ReadFile(path)
	s := string(got)
	if strings.Count(s, hostsBegin) != 1 || !strings.Contains(s, "100.96.0.2\tpc2 pc2.cerver\r\n") {
		t.Fatalf("block wrong:\n%q", s)
	}
	if strings.Count(s, "\n") != strings.Count(s, "\r\n") {
		t.Fatalf("mixed line endings:\n%q", s)
	}
	WriteHosts(path, "")
	got, _ = os.ReadFile(path)
	if string(got) != orig {
		t.Fatalf("not restored:\n%q", got)
	}
	// No newline at the end of the file.
	os.WriteFile(path, []byte("127.0.0.1 localhost\r\n::1 localhost"), 0644)
	WriteHosts(path, HostsBlock(map[string]string{"100.96.0.2": "pc"}))
	got, _ = os.ReadFile(path)
	if !strings.HasPrefix(string(got), "127.0.0.1 localhost\r\n::1 localhost\r\n"+hostsBegin+"\r\n") {
		t.Fatalf("%q", got)
	}
}

func TestRenamedOnlyNewName(t *testing.T) {
	b := HostsBlockNames(map[string][]string{"100.96.0.1": {ShownName(Peer{Name: "eyals-mac-mini", Label: "Mac-mini"})}})
	if !strings.Contains(b, "mac-mini mac-mini.cerver") || strings.Contains(b, "eyals-mac-mini") {
		t.Fatal(b)
	}
}
