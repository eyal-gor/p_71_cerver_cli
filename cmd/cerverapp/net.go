//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
)

// Cerver net in the tray: whether this PC is on your network (from the
// status file the network service writes every few seconds), and Connect /
// Disconnect, which run `cerver net install` / `uninstall` as admin (the
// Windows "allow changes" prompt), like the Mac app's password prompt.

type netState struct {
	Name    string `json:"name"`
	IP      string `json:"ip"`
	Relay   bool   `json:"relay_connected"`
	Updated int64  `json:"updated"`
	Pending bool   `json:"pending"`
	Peers   []struct {
		Name      string `json:"name"`
		Connected bool   `json:"connected"`
	} `json:"peers"`
}

func netStatusPath() string {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		pd = `C:\ProgramData`
	}
	return filepath.Join(pd, "Cerver", "cerver-net.json")
}

// readNet: the network's state, or nil when the service isn't running.
func readNet() *netState {
	b, err := os.ReadFile(netStatusPath())
	if err != nil {
		return nil
	}
	var st netState
	if json.Unmarshal(b, &st) != nil || time.Since(time.Unix(st.Updated, 0)) > time.Minute {
		return nil // left over from a service that stopped
	}
	return &st
}

// netLine: one line for the tray menu.
func netLine(st *netState) string {
	if st == nil {
		return "Network: off"
	}
	if st.Pending {
		return "Network: waiting for your approval (check your email)"
	}
	on := 0
	for _, p := range st.Peers {
		if p.Connected {
			on++
		}
	}
	return fmt.Sprintf("Network: %s · %s · %d of %d devices connected", st.Name, st.IP, on, len(st.Peers))
}

// runElevated runs cerver.exe with args as admin. It returns once Windows
// has started it (or the person said no to the prompt).
func runElevated(args string) error {
	verb, _ := syscall.UTF16PtrFromString("runas")
	exe, _ := syscall.UTF16PtrFromString(cerverBin())
	params, _ := syscall.UTF16PtrFromString(args)
	dir, _ := syscall.UTF16PtrFromString(cdir())
	return windows.ShellExecute(0, verb, exe, params, dir, windows.SW_HIDE)
}

func netTray() {
	status := systray.AddMenuItem(netLine(readNet()), "")
	status.Disable()
	toggle := systray.AddMenuItem("Connect this PC to your network", "Asks Windows for admin rights once")
	go func() {
		for {
			st := readNet()
			status.SetTitle(netLine(st))
			if st == nil {
				toggle.SetTitle("Connect this PC to your network")
			} else {
				toggle.SetTitle("Disconnect from your network")
			}
			time.Sleep(3 * time.Second)
		}
	}()
	go func() {
		for range toggle.ClickedCh {
			args := fmt.Sprintf(`net install --home "%s"`, home())
			if readNet() != nil {
				args = "net uninstall"
			}
			if err := runElevated(args); err != nil {
				log.Printf("cerver %s: %v", args, err) // also when the prompt was declined
			}
		}
	}()
}
