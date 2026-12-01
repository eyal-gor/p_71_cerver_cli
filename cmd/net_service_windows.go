package cmd

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/eyal-gor/p_71_cerver_cli/internal/wintun"
)

// The Windows service "cerver-net": starts with Windows, runs
// `cerver net service --name <pc> --home <your profile>` as the system, and
// Windows starts it again when it stops (also after it updated itself).

const winNetSvc = "cerver-net"

func winNetInstall(name, home string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("can't reach the Windows service manager: %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(winNetSvc)
	existing := err == nil
	if existing {
		winStopService(s)
	}
	// Only now can the program be replaced: a running one can't.
	var cerr error
	for i := 0; i < 10; i++ {
		if cerr = copySelf(svcBinary); cerr == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if cerr != nil {
		return fmt.Errorf("copying cerver to %s: %w", svcBinary, cerr)
	}
	if err := wintun.Ensure(filepath.Dir(svcBinary)); err != nil {
		return fmt.Errorf("wintun.dll: %w", err)
	}
	args := []string{"net", "service", "--name", name, "--home", home}
	if existing {
		cfg, err := s.Config()
		if err != nil {
			return err
		}
		line := syscall.EscapeArg(svcBinary)
		for _, a := range args {
			line += " " + syscall.EscapeArg(a)
		}
		cfg.BinaryPathName = line
		cfg.StartType = mgr.StartAutomatic
		if err := s.UpdateConfig(cfg); err != nil {
			return fmt.Errorf("updating the service: %w", err)
		}
	} else {
		s, err = m.CreateService(winNetSvc, svcBinary, mgr.Config{
			DisplayName: "Cerver net",
			Description: "Keeps this PC on your Cerver network (a private WireGuard network between your devices).",
			StartType:   mgr.StartAutomatic,
		}, args...)
		if err != nil {
			return fmt.Errorf("creating the service: %w", err)
		}
	}
	defer s.Close()
	// Start again after any stop that wasn't asked for: crash, error, or a self-update.
	restart := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: 10 * time.Second}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{restart, restart, restart}, 60); err != nil {
		fmt.Printf("Couldn't set the service to restart itself: %v\n", err)
	}
	s.SetRecoveryActionsOnNonCrashFailures(true)
	if err := s.Start(); err != nil {
		return fmt.Errorf("starting the service: %w", err)
	}
	for i := 0; i < 20; i++ {
		st, err := s.Query()
		if err == nil && st.State == svc.Running {
			return nil
		}
		if err == nil && st.State == svc.Stopped {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	st, _ := s.Query()
	if st.State == svc.Running {
		return nil
	}
	return fmt.Errorf("the service didn't stay up; see %s", svcLog)
}

func winNetUninstall() {
	if m, err := mgr.Connect(); err == nil {
		if s, err := m.OpenService(winNetSvc); err == nil {
			winStopService(s)
			s.Delete()
			s.Close()
		}
		m.Disconnect()
	}
	winFirewallRemove()
	// The program may take a moment to let go of its files.
	dll := filepath.Join(filepath.Dir(svcBinary), "wintun.dll")
	os.Remove(dll + ".old")
	os.Remove(svcBinary + ".old")
	for i := 0; i < 10; i++ {
		if err := os.Remove(dll); err == nil || os.IsNotExist(err) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// winStopService stops it and waits (up to 20 s) until it has.
func winStopService(s *mgr.Service) {
	st, err := s.Query()
	if err != nil || st.State == svc.Stopped {
		return
	}
	s.Control(svc.Stop)
	for i := 0; i < 40; i++ {
		if st, err := s.Query(); err != nil || st.State == svc.Stopped {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// netService is what the service runs. Its output goes to the log.
func netService(args []string) error {
	inService, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if !inService {
		return fmt.Errorf("this is what the Cerver net service runs; to install it: %s", netAdminCmd("net install"))
	}
	os.MkdirAll(filepath.Dir(svcLog), 0o755)
	if fi, err := os.Stat(svcLog); err == nil && fi.Size() > 10<<20 {
		os.Truncate(svcLog, 0) // keep it from growing forever
	}
	if f, err := os.OpenFile(svcLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		os.Stdout, os.Stderr = f, f
		log.SetOutput(f)
		windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, windows.Handle(f.Fd()))
		windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd()))
	}
	fmt.Printf("%s Cerver net service starting (%s)\n", time.Now().Format(time.RFC3339), strings.Join(args, " "))
	return svc.Run(winNetSvc, &netServiceHandler{args: args})
}

type netServiceHandler struct{ args []string }

func (h *netServiceHandler) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- netRun(ctx, h.args) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				select { // let it take its names out of the hosts file and close the interface
				case <-done:
				case <-time.After(15 * time.Second):
				}
				return false, 0
			}
		case err := <-done:
			// It stopped on its own: updated, or failed. Report a failure so
			// Windows starts it again (the recovery actions set at install).
			if err != nil {
				fmt.Printf("%s stopped: %v\n", time.Now().Format(time.RFC3339), err)
			}
			return true, 1
		}
	}
}
