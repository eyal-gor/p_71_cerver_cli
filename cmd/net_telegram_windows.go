//go:build windows

package cmd

import "os/exec"

func chownLike(path, ref string)              {}
func runAsOwnerOf(cmd *exec.Cmd, home string) {}
