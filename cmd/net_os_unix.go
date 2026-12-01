//go:build !windows

package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"strings"

	"golang.zx2c4.com/wireguard/tun"
)

// Cerver net on macOS and Linux. Windows: net_os_windows.go.

var (
	hostsFile     = "/etc/hosts"
	netStatusFile = "/var/run/cerver-net.json"
	svcBinary     = "/usr/local/lib/cerver/cerver"
	svcLog        = "/var/log/cerver-net.log"
)

func netSupported() bool { return runtime.GOOS == "darwin" || runtime.GOOS == "linux" }

func netIsAdmin() bool { return os.Geteuid() == 0 }

// netAdminCmd is how to run a cerver command as admin here.
func netAdminCmd(sub string) string { return "sudo cerver " + sub }

// netUseOwnersHome: under sudo, keep using the person's own ~/.cerver (key and credentials).
func netUseOwnersHome() {
	if su := os.Getenv("SUDO_USER"); su != "" {
		if u, err := user.Lookup(su); err == nil {
			os.Setenv("HOME", u.HomeDir)
		}
	}
}

// netOwnersHome is the home folder of the person who ran sudo.
func netOwnersHome() string {
	if su := os.Getenv("SUDO_USER"); su != "" {
		if u, err := user.Lookup(su); err == nil {
			return u.HomeDir
		}
	}
	h, _ := os.UserHomeDir()
	return h
}

func netCreateTUN() (tun.Device, error) {
	name := "cerver0"
	if runtime.GOOS == "darwin" {
		name = "utun"
	}
	return tun.CreateTUN(name, 1280)
}

// configureInterface gives the interface its address and routes the network to it.
func configureInterface(ifname, ip, prefix string) error {
	var cmds [][]string
	switch runtime.GOOS {
	case "darwin":
		cmds = [][]string{
			{"ifconfig", ifname, "inet", ip, ip, "netmask", "255.255.255.255", "up"},
			{"route", "-q", "-n", "add", "-net", prefix, "-interface", ifname},
		}
	case "linux":
		cmds = [][]string{
			{"ip", "addr", "add", ip + "/16", "dev", ifname},
			{"ip", "link", "set", ifname, "up", "mtu", "1280"},
		}
	}
	for _, c := range cmds {
		if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v: %s", strings.Join(c, " "), err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// netFlushNames makes the system see a changed hosts file at once.
func netFlushNames() {
	if runtime.GOOS == "darwin" {
		exec.Command("dscacheutil", "-flushcache").Run()
		exec.Command("killall", "-HUP", "mDNSResponder").Run()
	}
}

func netService([]string) error {
	return fmt.Errorf("cerver net service is what the Windows service runs; here use: sudo cerver net install")
}

func winNetInstall(name, home string) error { return fmt.Errorf("not Windows") }
func winNetUninstall()                      {}
