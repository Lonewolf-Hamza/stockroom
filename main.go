// Stockroom: inventory software for any business. One program, runs on Mac, Windows and Linux.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/Lonewolf-Hamza/stockroom/internal/app"
	"github.com/Lonewolf-Hamza/stockroom/web"
)

var version = "dev"

func defaultDataDir() string {
	if d := os.Getenv("STOCKROOM_DATA"); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "Stockroom")
}

func main() {
	dataDir := flag.String("data", defaultDataDir(), "folder where Stockroom keeps its database")
	addr := flag.String("addr", envOr("STOCKROOM_ADDR", ":8080"), "address to listen on; \":8080\" lets others on your network connect, \"127.0.0.1:8080\" keeps it to this computer")
	noBrowser := flag.Bool("no-browser", os.Getenv("STOCKROOM_NO_BROWSER") != "", "don't open a browser window on start (for servers)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("Stockroom", version)
		return
	}

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		fatal("Can't create the data folder %s: %v", *dataDir, err)
	}
	dbPath := filepath.Join(*dataDir, "stockroom.db")
	db, err := app.OpenDB(dbPath)
	if err != nil {
		fatal("Can't open the database %s: %v", dbPath, err)
	}
	defer db.Close()

	srv := &app.Server{DB: db, Version: version, Static: web.Static}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE is_owner=1`).Scan(&n)
	if n == 0 {
		srv.SetupToken = randomHex(16)
	}

	ln, err := listen(*addr)
	if err != nil {
		fatal("Can't start: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	local := fmt.Sprintf("http://localhost:%d/", port)
	open := local
	if srv.SetupToken != "" {
		open = local + "setup?token=" + srv.SetupToken
	}

	fmt.Println()
	fmt.Println("  Stockroom", version, "is running.")
	fmt.Println("  Data folder:", *dataDir)
	fmt.Println()
	fmt.Println("  On this computer:   ", local)
	host, _, _ := net.SplitHostPort(*addr)
	if host == "" || host == "0.0.0.0" || host == "::" {
		for _, ip := range lanIPs() {
			fmt.Printf("  Others on your network: http://%s:%d/\n", ip, port)
		}
	}
	if srv.SetupToken != "" {
		fmt.Println()
		fmt.Println("  First time? Create the Owner account here:")
		fmt.Println("  ", open)
	}
	fmt.Println()
	fmt.Println("  Keep this window open while people use Stockroom. Close it (or press Ctrl+C) to stop.")
	fmt.Println()

	hs := &http.Server{Handler: logRequests(srv.Handler()), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal("Server stopped: %v", err)
		}
	}()
	if !*noBrowser {
		go func() { time.Sleep(400 * time.Millisecond); openBrowser(open) }()
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	fmt.Println("Stopping Stockroom…")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hs.Shutdown(ctx)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// listen uses the requested port, or the next free one if it's taken (only when the default was kept).
func listen(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil {
		return ln, nil
	}
	host, portStr, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		return nil, err
	}
	port, _ := strconv.Atoi(portStr)
	for p := port + 1; p < port+20; p++ {
		if ln, err2 := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(p))); err2 == nil {
			return ln, nil
		}
	}
	return nil, err
}

func lanIPs() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLinkLocalUnicast() {
				out = append(out, ipn.IP.String())
			}
		}
	}
	return out
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	cmd.Start()
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		if os.Getenv("STOCKROOM_LOG") != "" {
			log.Printf("%s %s", r.Method, r.URL.Path)
		}
	})
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "\n  "+format+"\n\n", a...)
	if runtime.GOOS == "windows" {
		fmt.Fprintln(os.Stderr, "  Press Enter to close.")
		fmt.Scanln()
	}
	os.Exit(1)
}
