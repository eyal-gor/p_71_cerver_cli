package cmd

import (
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"

	"github.com/eyal-gor/p_71_cerver_cli/internal/wintun"
)

// Cerver net on Windows: a Wintun interface named "Cerver", the same managed
// block in the hosts file, and a Windows service (net_service_windows.go).
// The service runs from Program Files (only admins can write there, so no
// one else can swap the program or wintun.dll); its log and the status file
// for the tray app live in ProgramData\Cerver.

var (
	hostsFile     = filepath.Join(winDir("SystemRoot", `C:\Windows`), "System32", "drivers", "etc", "hosts")
	netStatusFile = filepath.Join(winDir("ProgramData", `C:\ProgramData`), "Cerver", "cerver-net.json")
	svcBinary     = filepath.Join(winDir("ProgramFiles", `C:\Program Files`), "Cerver", "cerver.exe")
	svcLog        = filepath.Join(winDir("ProgramData", `C:\ProgramData`), "Cerver", "cerver-net.log")
)

func winDir(env, def string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	return def
}

func netSupported() bool { return true }

// netIsAdmin: this process runs elevated (Run as administrator, or a service).
func netIsAdmin() bool { return windows.GetCurrentProcessToken().IsElevated() }

func netAdminCmd(sub string) string {
	return "cerver " + sub + " (in a terminal opened with Run as administrator)"
}

func netUseOwnersHome() {}

// netOwnersHome: elevating with UAC keeps the person's own profile folder.
func netOwnersHome() string { h, _ := os.UserHomeDir(); return h }

// The same adapter identity every time, so Windows sees one network, not "Network 2, 3, …".
var cerverNetGUID = windows.GUID{Data1: 0x6f1d8a52, Data2: 0x3c8e, Data3: 0x4b1a, Data4: [8]byte{0x9e, 0x07, 0xc3, 0xa7, 0xe5, 0xf2, 0xb9, 0x41}}

var winTun tun.Device

func netCreateTUN() (tun.Device, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	// wireguard-go loads wintun.dll from the program's own folder.
	if err := wintun.Ensure(filepath.Dir(exe)); err != nil {
		return nil, fmt.Errorf("wintun.dll: %w", err)
	}
	tun.WintunTunnelType = "Cerver"
	tun.WintunStaticRequestedGUID = &cerverNetGUID
	d, err := tun.CreateTUN("Cerver", 1280)
	winTun = d
	return d, err
}

// configureInterface gives the interface its address (with the network's
// prefix, so Windows routes the whole network to it), sets the MTU, and lets
// the other devices in through Windows Firewall. Who may really connect is
// still up to this device's access rules (cerver net access).
func configureInterface(ifname, ip, prefix string) error {
	nt, ok := winTun.(*tun.NativeTun)
	if !ok {
		return fmt.Errorf("no Wintun interface")
	}
	luid := winipcfg.LUID(nt.LUID())
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return fmt.Errorf("bad address %q", ip)
	}
	bits := 16
	if p, err := netip.ParsePrefix(prefix); err == nil {
		bits = p.Bits()
	}
	if err := luid.SetIPAddressesForFamily(windows.AF_INET, []netip.Prefix{netip.PrefixFrom(addr, bits)}); err != nil {
		return fmt.Errorf("setting %s on %s: %w", ip, ifname, err)
	}
	if row, err := luid.IPInterface(windows.AF_INET); err == nil {
		row.NLMTU = 1280
		row.SitePrefixLength = 0 // IPv4: must be 0 or Set fails
		if err := row.Set(); err != nil {
			fmt.Printf("Couldn't set the MTU on %s: %v\n", ifname, err)
		}
	}
	winFirewallAllow(ip, prefix)
	return nil
}

const winFirewallRule = "Cerver-net"

// winFirewallAllow lets devices on the network reach this one's address.
// Only packets to our own network address match, not the rest of the PC.
func winFirewallAllow(ip, prefix string) {
	winFirewallRemove()
	out, err := winHidden("netsh", "advfirewall", "firewall", "add", "rule", "name="+winFirewallRule,
		"dir=in", "action=allow", "protocol=any", "profile=any", "localip="+ip, "remoteip="+prefix).CombinedOutput()
	if err != nil {
		fmt.Printf("Couldn't open Windows Firewall for your other devices: %v: %s\n", err, strings.TrimSpace(string(out)))
	}
}

func winFirewallRemove() {
	winHidden("netsh", "advfirewall", "firewall", "delete", "rule", "name="+winFirewallRule).Run()
}

// netFlushNames makes Windows read the hosts file again.
func netFlushNames() { winHidden("ipconfig", "/flushdns").Run() }

// winHidden runs a command without flashing a console window.
func winHidden(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return c
}
