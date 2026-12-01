package wintun

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// Built reports whether this program carries its own wintun.dll.
func Built() bool {
	data, _ := dllFS.ReadFile(dllPath)
	return len(data) > 0
}

// Ensure writes the built-in wintun.dll into dir (the folder of the running
// program) unless the same file is already there.
func Ensure(dir string) error {
	dst := filepath.Join(dir, "wintun.dll")
	data, _ := dllFS.ReadFile(dllPath)
	if len(data) == 0 {
		if _, err := os.Stat(dst); err == nil {
			return nil // a build without it, but one is in place
		}
		return fmt.Errorf("this cerver.exe was built without wintun.dll and there is none in %s; get it from wintun.net (version %s) and put it there", dir, Version)
	}
	if old, err := os.ReadFile(dst); err == nil && bytes.Equal(old, data) {
		return nil
	}
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	// A DLL that's loaded can't be overwritten, but it can be renamed.
	old := dst + ".old"
	os.Remove(old)
	if err := os.Rename(dst, old); err != nil && !os.IsNotExist(err) {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Rename(old, dst)
		return err
	}
	os.Remove(old) // fails while the old one is still loaded; it goes next time
	return nil
}
