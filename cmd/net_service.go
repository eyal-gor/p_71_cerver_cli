package cmd

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/eyal-gor/p_71_cerver_cli/internal/wgnet"
)

var wgnetWriteHosts = wgnet.WriteHosts

// stopLaunchd stops the service and waits (up to 10 s) until launchd has
// really let go of it; bootout returns before that.
func stopLaunchd() {
	exec.Command("launchctl", "bootout", "system/"+svcLabel).Run()
	for i := 0; i < 20; i++ {
		if exec.Command("launchctl", "print", "system/"+svcLabel).Run() != nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// `sudo cerver net install` keeps this device on your network all the time:
// it starts with the computer and restarts itself if it stops.
// `sudo cerver net uninstall` takes it off again.

// svcBinary and svcLog are set per OS (net_os_*.go). On Windows the service
// is "cerver-net" (net_service_windows.go).
const (
	svcLabel = "ai.cerver.net"
	svcPlist = "/Library/LaunchDaemons/ai.cerver.net.plist"
	svcUnit  = "/etc/systemd/system/cerver-net.service"
)

func netInstall(args []string) error {
	fs := flag.NewFlagSet("net install", flag.ContinueOnError)
	host, _ := os.Hostname()
	name := fs.String("name", strings.TrimSuffix(host, ".local"), "This device's name in your network")
	homeFlag := fs.String("home", "", "Whose Cerver sign-in to use (default: yours)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !netIsAdmin() {
		return fmt.Errorf("installing a system service needs admin rights: %s", netAdminCmd("net install"))
	}
	home := netOwnersHome()
	if *homeFlag != "" {
		home = *homeFlag // the Windows app passes the signed-in person's, in case another admin approved
	}
	if _, err := os.Stat(filepath.Join(home, ".cerver", "cerver.env")); err != nil {
		how := "cerver.ai/install.sh"
		if runtime.GOOS == "windows" {
			how = "irm https://cerver.ai/install.ps1 | iex"
		}
		return fmt.Errorf("no Cerver credentials in %s — run %s first", filepath.Join(home, ".cerver"), how)
	}
	// Run a copy in a fixed place, so the service doesn't depend on where
	// this binary happens to be (temp folders get cleaned). Install again after
	// `cerver update` to move the service to the new version.
	// (Windows copies it itself, after stopping the running service.)
	if runtime.GOOS != "windows" {
		if err := copySelf(svcBinary); err != nil {
			return fmt.Errorf("copying cerver to %s: %w", svcBinary, err)
		}
	}

	switch runtime.GOOS {
	case "windows":
		if err := winNetInstall(*name, home); err != nil {
			return err
		}
	case "darwin":
		stopLaunchd()
		if err := os.WriteFile(svcPlist, []byte(launchdPlist(*name, home)), 0644); err != nil {
			return err
		}
		// launchd can still be finishing the old one ("Bootstrap failed: 5");
		// give it a few tries.
		var last error
		for i := 0; i < 5; i++ {
			out, err := exec.Command("launchctl", "bootstrap", "system", svcPlist).CombinedOutput()
			if err == nil {
				last = nil
				break
			}
			last = fmt.Errorf("launchctl: %v: %s", err, strings.TrimSpace(string(out)))
			stopLaunchd()
			time.Sleep(time.Second)
		}
		if last != nil {
			return last
		}
	case "linux":
		if err := os.WriteFile(svcUnit, []byte(systemdUnit(*name, home)), 0644); err != nil {
			return err
		}
		for _, c := range [][]string{{"systemctl", "daemon-reload"}, {"systemctl", "enable", "--now", "cerver-net"}, {"systemctl", "restart", "cerver-net"}} {
			if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
				return fmt.Errorf("%s: %v: %s", strings.Join(c, " "), err, strings.TrimSpace(string(out)))
			}
		}
	default:
		return fmt.Errorf("cerver net runs on macOS, Linux and Windows")
	}
	fmt.Printf("%s now stays on your Cerver network, also after restarts.\n", *name)
	fmt.Printf("See your devices: cerver net   ·   Log: %s   ·   Stop: %s\n", svcLog, netAdminCmd("net uninstall"))
	return nil
}

func netUninstall() error {
	if !netIsAdmin() {
		return fmt.Errorf("needs admin rights: %s", netAdminCmd("net uninstall"))
	}
	switch runtime.GOOS {
	case "windows":
		winNetUninstall()
	case "darwin":
		exec.Command("launchctl", "bootout", "system/"+svcLabel).Run()
		os.Remove(svcPlist)
	case "linux":
		exec.Command("systemctl", "disable", "--now", "cerver-net").Run()
		os.Remove(svcUnit)
		exec.Command("systemctl", "daemon-reload").Run()
	}
	os.Remove(svcBinary)
	os.Remove(filepath.Dir(svcBinary)) // only if empty
	os.Remove(netStatusFile)
	os.Remove(svcLog)
	if runtime.GOOS == "windows" {
		os.Remove(filepath.Dir(svcLog)) // ProgramData\Cerver, only if empty
	}
	// The service clears its names on a clean stop; make sure.
	updateNamesOff()
	fmt.Println("This device left your Cerver network and won't rejoin on restart.")
	return nil
}

func updateNamesOff() {
	if b, err := os.ReadFile(hostsFile); err == nil && strings.Contains(string(b), "cerver net") {
		_ = writeHostsEmpty()
	}
}

func launchdPlist(name, home string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + svcLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + svcBinary + `</string>
		<string>net</string><string>up</string>
		<string>--name</string><string>` + xmlEscape(name) + `</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict><key>HOME</key><string>` + xmlEscape(home) + `</string></dict>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><true/>
	<key>ThrottleInterval</key><integer>10</integer>
	<key>StandardOutPath</key><string>` + svcLog + `</string>
	<key>StandardErrorPath</key><string>` + svcLog + `</string>
</dict>
</plist>
`
}

func systemdUnit(name, home string) string {
	return `[Unit]
Description=Cerver net (private network between your devices)
After=network-online.target
Wants=network-online.target

[Service]
Environment=HOME=` + home + `
ExecStart=` + svcBinary + ` net up --name "` + strings.ReplaceAll(name, `"`, ``) + `"
Restart=always
RestartSec=10
StandardOutput=append:` + svcLog + `
StandardError=append:` + svcLog + `

[Install]
WantedBy=multi-user.target
`
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func copySelf(dst string) error {
	src, err := os.Executable()
	if err != nil {
		return err
	}
	if src, err = filepath.EvalSymlinks(src); err != nil {
		return err
	}
	if src == dst {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func writeHostsEmpty() error { return wgnetWriteHosts(hostsFile, "") }
