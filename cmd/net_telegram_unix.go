//go:build !windows

package cmd

import (
	"os"
	"os/exec"
	"syscall"
)

// chownLike gives path to whoever owns ref (the service runs as admin; files
// it makes in the person's home should be theirs).
func chownLike(path, ref string) {
	if fi, err := os.Stat(ref); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			_ = os.Chown(path, int(st.Uid), int(st.Gid))
		}
	}
}

// runAsOwnerOf runs cmd as the person who owns home, when we are admin.
func runAsOwnerOf(cmd *exec.Cmd, home string) {
	if fi, err := os.Stat(home); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && os.Geteuid() == 0 {
			cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: st.Uid, Gid: st.Gid}}
		}
	}
}

// ownerUID is the user id of whoever owns home.
func ownerUID(home string) int {
	if fi, err := os.Stat(home); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			return int(st.Uid)
		}
	}
	return os.Getuid()
}
