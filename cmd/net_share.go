package cmd

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mdp/qrterminal/v3"
)

// netShare gives one file a link that your other devices can open over your
// Cerver network: a phone downloads what a computer built, with no upload to
// anywhere. The file is served only on this device's network address
// (100.96.x.y), so nothing outside your network can reach it, and only that
// one file is served.
//
//	cerver net share ./app.apk             # link + QR code, for 60 minutes
//	cerver net share ./report.pdf --minutes 10
func netShare(args []string) error {
	fs := flag.NewFlagSet("net share", flag.ContinueOnError)
	port := fs.Int("port", 8799, "Port to serve on")
	minutes := fs.Int("minutes", 60, "Stop by itself after this many minutes")
	// The file may come before the flags: cerver net share ./app.apk --minutes 10
	if len(args) > 1 && !strings.HasPrefix(args[0], "-") {
		args = append(append([]string{}, args[1:]...), args[0])
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: cerver net share <file> [--minutes 60] [--port 8799]")
	}
	path := fs.Arg(0)
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a folder. Share one file (zip the folder first)", path)
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	ip := netOwnAddress(addrs)
	if ip == "" {
		return fmt.Errorf("this computer is not on your Cerver network. Join first: sudo cerver net install")
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, fmt.Sprint(*port)))
	if err != nil {
		// The port is taken: let the system pick a free one.
		if ln, err = net.Listen("tcp", net.JoinHostPort(ip, "0")); err != nil {
			return err
		}
	}
	name := filepath.Base(path)
	link := shareURL(ip, ln.Addr().(*net.TCPAddr).Port, name)

	mux := http.NewServeMux()
	mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		http.ServeFile(w, r, path)
		fmt.Printf("  downloaded by %s\n", r.RemoteAddr)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	fmt.Printf("%s (%s) is at:\n\n  %s\n\n", name, sizeWords(info.Size()), link)
	qrterminal.GenerateWithConfig(link, qrterminal.Config{Level: qrterminal.L, Writer: os.Stdout, HalfBlocks: true, BlackChar: qrterminal.BLACK_BLACK, WhiteChar: qrterminal.WHITE_WHITE, BlackWhiteChar: qrterminal.BLACK_WHITE, WhiteBlackChar: qrterminal.WHITE_BLACK, QuietZone: 2})
	fmt.Printf("\nOpen the link, or scan the code, on another of your devices (see them: cerver net).\n")
	fmt.Printf("That device must have its Cerver network on. Nothing outside your network can open it.\n")
	fmt.Printf("It stops in %d minutes, or now with Ctrl-C.\n", *minutes)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(*minutes)*time.Minute)
	defer cancel()
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		return err
	}
	fmt.Println("Stopped sharing.")
	return nil
}

// netOwnAddress is this device's address on the Cerver network (100.96.x.y),
// or "" when it is not on it.
func netOwnAddress(addrs []net.Addr) string {
	_, cerverNet, _ := net.ParseCIDR("100.96.0.0/16")
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip != nil && cerverNet.Contains(ip) {
			return ip.String()
		}
	}
	return ""
}

// shareURL is the link another device opens. The file name is escaped, so a
// name with spaces still makes one working link.
func shareURL(ip string, port int, name string) string {
	return fmt.Sprintf("http://%s/%s", net.JoinHostPort(ip, fmt.Sprint(port)), url.PathEscape(name))
}

func sizeWords(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
