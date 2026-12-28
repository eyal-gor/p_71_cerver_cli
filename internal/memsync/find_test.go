package memsync

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFindNotes(t *testing.T) {
	home := t.TempDir()
	for _, f := range []string{"Code/p_1_x", "Code/empty", "Documents/private", "Code/.hidden"} {
		os.MkdirAll(filepath.Join(home, f), 0o755)
		s, _ := NotesShare(home, filepath.Join(home, f))
		d, _ := ShareDir(home, s)
		os.MkdirAll(d, 0o755)
		if f != "Code/empty" {
			os.WriteFile(filepath.Join(d, "a.md"), nil, 0o644)
		}
	}
	d, _ := ShareDir(home, "notes:.")
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "a.md"), nil, 0o644)
	if got := FindNotes(home); !slices.Equal(got, []string{"notes:.", "notes:Code/p_1_x"}) {
		t.Fatal(got)
	}
}
