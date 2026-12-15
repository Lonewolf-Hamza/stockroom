// Stockroom: inventory software for any business. One program, runs on Mac, Windows and Linux.
package main

import (
	"bufio"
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
	"strings"
	"syscall"
	"time"

	"github.com/Lonewolf-Hamza/stockroom/internal/app"
	"github.com/Lonewolf-Hamza/stockroom/web"
)

var version = "dev"

// interactive is false when running as a background service: nobody is there to press Enter.
var interactive = true

func defaultDataDir() string {
	if d := os.Getenv("STOCKROOM_DATA"); d != "" {
		return d
	}
	if runtime.GOOS == "windows" && isService() {
		return filepath.Join(os.Getenv("ProgramData"), "Stockroom")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "Stockroom")
}

const confTemplate = `# Stockroom settings. One setting per line, NAME=value. Lines starting with # are ignored.
# Restart Stockroom after changing this file. Settings given on the command line win over these.

# Address and port to listen on. ":8080" lets others on the network connect; "127.0.0.1:8080" keeps it to this computer.
# ADDR=:8080

# Database. Leave unset to keep everything in stockroom.db in this folder (simplest).
# For MySQL 8.0.13+ or MariaDB 10.2+, create an empty database and a user for it, then:
# DB=mysql://stockroom:YOUR-PASSWORD@127.0.0.1:3306/stockroom
# Add ?tls=true to the end if your database server requires an encrypted connection.

# HTTPS: paths to a certificate and its private key (PEM files).
# TLS_CERT=C:\Stockroom\certs\stockroom.crt
# TLS_KEY=C:\Stockroom\certs\stockroom.key

# Set to 1 when Stockroom sits behind IIS, nginx, Apache or Caddy that handles HTTPS for it.
# BEHIND_PROXY=1
`

// loadConf reads NAME=value lines from stockroom.conf in the data folder, creating a commented template if it's missing.
func loadConf(dir string) map[string]string {
	path := filepath.Join(dir, "stockroom.conf")
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		os.WriteFile(path, []byte(strings.ReplaceAll(confTemplate, "\n", lineEnd())), 0o600)
		return map[string]string{}
	}
	if err != nil {
		return map[string]string{}
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			out[strings.ToUpper(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return out
}

func lineEnd() string {
	if runtime.GOOS == "windows" {
		return "\r\n"
	}
	return "\n"
}

func main() {
	dataDir := flag.String("data", defaultDataDir(), "folder where Stockroom keeps its data and stockroom.conf")
	addr := flag.String("addr", "", "address to listen on (default \":8080\"); \"127.0.0.1:8080\" keeps it to this computer")
	dbURL := flag.String("db", "", "database: leave empty for the built-in file, or mysql://user:password@host:3306/database")
	tlsCert := flag.String("tls-cert", "", "HTTPS certificate file (PEM)")
	tlsKey := flag.String("tls-key", "", "HTTPS private key file (PEM)")
	proxy := flag.Bool("behind-proxy", false, "trust X-Forwarded-For/-Proto from a reverse proxy (IIS, nginx, Caddy)")
	resetPw := flag.String("reset-password", "", "give this username a new temporary password (for a forgotten Admin password) and exit")
	backupTo := flag.String("backup", "", "write a complete backup to this file (a new .db file) and exit; for scheduled backups")
	copyTo := flag.String("copy-to", "", "copy all data into another, empty database (e.g. mysql://…) and exit")
	noBrowser := flag.Bool("no-browser", os.Getenv("STOCKROOM_NO_BROWSER") != "", "don't open a browser window on start (for servers)")
	installSvc := flag.Bool("install-service", false, "Windows: install Stockroom as a service that starts with the computer")
	uninstallSvc := flag.Bool("uninstall-service", false, "Windows: remove the Stockroom service (data is kept)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	desktop := flag.Bool("desktop", edition == "desktop", "open Stockroom in its own window (the Windows app)")
	choose := flag.Bool("choose", false, "desktop app: show the start screen to switch between this computer and a company server")
	flag.Parse()
	if edition == "desktop" {
		interactive = false // no console window: errors are shown in a message box
	}
	if *showVersion {
		fmt.Println("Stockroom", version)
		return
	}
	service := isService()
	if service || os.Getenv("INVOCATION_ID") != "" { // a Windows service, or started by systemd
		interactive = false
	}

	abs, err := filepath.Abs(*dataDir)
	if err == nil {
		*dataDir = abs
	}
	if *uninstallSvc {
		if err := uninstallService(); err != nil {
			fatal("%v", err)
		}
		fmt.Println("\n  The Stockroom service was removed. Your data is still in", *dataDir)
		return
	}
	oneOff := *installSvc || *backupTo != "" || *copyTo != "" || *resetPw != ""
	if *desktop && !oneOff && !isService() {
		runDesktop(*dataDir, *choose)
		return
	}
	if *installSvc {
		if !flagSet("data") {
			*dataDir = filepath.Join(os.Getenv("ProgramData"), "Stockroom")
		}
		if err := os.MkdirAll(*dataDir, 0o700); err != nil {
			fatal("Can't create the data folder %s: %v", *dataDir, err)
		}
		conf := loadConf(*dataDir)
		port := portOf(pick(*addr, "ADDR", conf, ":8080"))
		if err := installService([]string{"--data", *dataDir, "--no-browser"}, port); err != nil {
			fatal("%v", err)
		}
		fmt.Printf("\n  Stockroom is installed as a Windows service and is starting.\n  It starts by itself whenever this computer starts.\n\n  Data and settings: %s\n  Open: http://localhost:%s/\n\n", *dataDir, port)
		fmt.Println("  The first-time setup link is written to", filepath.Join(*dataDir, "setup-link.txt"))
		return
	}

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		fatal("Can't create the data folder %s: %v", *dataDir, err)
	}
	conf := loadConf(*dataDir)
	if service {
		// No window: write what would be printed to a log file in the data folder.
		if f, err := os.OpenFile(filepath.Join(*dataDir, "stockroom.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			os.Stdout, os.Stderr = f, f
			log.SetOutput(f)
		}
	}
	listenAddr := pick(*addr, "ADDR", conf, ":8080")
	dsn := pick(*dbURL, "DB", conf, "")
	cert, key := pick(*tlsCert, "TLS_CERT", conf, ""), pick(*tlsKey, "TLS_KEY", conf, "")
	behindProxy := *proxy || truthy(pick("", "BEHIND_PROXY", conf, ""))

	where := "the built-in database in " + *dataDir
	if dsn == "" {
		dsn = filepath.Join(*dataDir, "stockroom.db")
	} else {
		where = redact(dsn)
	}
	db, err := app.Open(dsn)
	if err != nil {
		fatal("Can't open %s: %v", where, err)
	}
	defer db.Close()

	if *resetPw != "" {
		pw, err := app.ResetPassword(db, *resetPw)
		if err != nil {
			fatal("%v", err)
		}
		fmt.Printf("\n  New temporary password for %s:  %s\n  They'll be asked to choose their own when they sign in.\n\n", *resetPw, pw)
		return
	}
	if *backupTo != "" {
		out := strings.NewReplacer("{date}", time.Now().Format("2006-01-02"), "{time}", time.Now().Format("150405")).Replace(*backupTo)
		if err := app.Backup(db, out); err != nil {
			fatal("Backup failed: %v", err)
		}
		fmt.Println("Backup written to", out)
		return
	}
	if *copyTo != "" {
		dst, err := app.Open(*copyTo)
		if err != nil {
			fatal("Can't open %s: %v", redact(*copyTo), err)
		}
		defer dst.Close()
		fmt.Printf("\n  Copying everything from %s\n  into %s …\n", where, redact(*copyTo))
		if err := app.CopyData(db, dst); err != nil {
			fatal("The copy didn't finish, and nothing was changed: %v", err)
		}
		fmt.Println("\n  Done. To use it, set DB= in stockroom.conf (or start with --db) and restart Stockroom.")
		fmt.Println("  Everyone will need to sign in again.")
		return
	}

	srv := &app.Server{DB: db, Version: version, Static: web.Static, TrustProxy: behindProxy}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE is_owner=1`).Scan(&n)
	linkFile := filepath.Join(*dataDir, "setup-link.txt")
	if n == 0 {
		srv.SetupToken = randomHex(16)
	} else {
		os.Remove(linkFile)
	}

	run := func(stop <-chan struct{}) error {
		ln, err := listen(listenAddr, !flagSet("addr") && conf["ADDR"] == "")
		if err != nil {
			return fmt.Errorf("can't start: %v", err)
		}
		scheme := "http"
		if cert != "" {
			scheme = "https"
		}
		port := ln.Addr().(*net.TCPAddr).Port
		local := fmt.Sprintf("%s://localhost:%d/", scheme, port)
		open := local
		if srv.SetupToken != "" {
			open = local + "setup?token=" + srv.SetupToken
			os.WriteFile(linkFile, []byte("Open this link on the server to create the Admin account (it works once):"+lineEnd()+open+lineEnd()), 0o600)
		}
		fmt.Println()
		fmt.Println("  Stockroom", version, "is running.", time.Now().Format("2006-01-02 15:04"))
		fmt.Println("  Data:", where)
		fmt.Println()
		fmt.Println("  On this computer:   ", local)
		host, _, _ := net.SplitHostPort(listenAddr)
		if host == "" || host == "0.0.0.0" || host == "::" {
			for _, ip := range lanIPs() {
				fmt.Printf("  Others on your network: %s://%s:%d/\n", scheme, ip, port)
			}
		}
		if srv.SetupToken != "" {
			fmt.Println()
			fmt.Println("  First time? Create the Admin account here:")
			fmt.Println("  ", open)
		}
		if interactive {
			fmt.Println()
			fmt.Println("  Keep this window open while people use Stockroom. Close it (or press Ctrl+C) to stop.")
		}
		fmt.Println()

		if host == "" || host == "0.0.0.0" || host == "::" {
			srv.PhoneURLs = func() []string {
				var out []string
				for _, ip := range lanIPs() {
					out = append(out, fmt.Sprintf("%s://%s:%d/", scheme, ip, port))
				}
				return out
			}
		}
		hs := &http.Server{Handler: logRequests(srv.Handler()), ReadHeaderTimeout: 10 * time.Second}
		errc := make(chan error, 1)
		go func() {
			if cert != "" {
				errc <- hs.ServeTLS(ln, cert, key)
			} else {
				errc <- hs.Serve(ln)
			}
		}()
		if !*noBrowser && interactive {
			go func() { time.Sleep(400 * time.Millisecond); openBrowser(open) }()
		}
		select {
		case err := <-errc:
			if !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("server stopped: %v", err)
			}
		case <-stop:
		}
		fmt.Println("Stopping Stockroom…")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hs.Shutdown(ctx)
		return nil
	}

	if service {
		if err := runService(run); err != nil {
			log.Println(err)
			os.Exit(1)
		}
		return
	}
	stop := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { <-sig; close(stop) }()
	if err := run(stop); err != nil {
		fatal("%v", err)
	}
}

func flagSet(name string) bool {
	set := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

// pick returns the command-line value, else STOCKROOM_<NAME> from the environment, else stockroom.conf, else def.
func pick(flagVal, name string, conf map[string]string, def string) string {
	if flagVal != "" {
		return flagVal
	}
	if v := os.Getenv("STOCKROOM_" + name); v != "" {
		return v
	}
	if v := conf[name]; v != "" {
		return v
	}
	return def
}

func truthy(s string) bool {
	switch strings.ToLower(s) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func portOf(addr string) string {
	_, p, err := net.SplitHostPort(addr)
	if err != nil || p == "" {
		return "8080"
	}
	return p
}

// redact hides the password in a database address before printing it.
func redact(dsn string) string {
	if i := strings.Index(dsn, "://"); i >= 0 {
		if at := strings.LastIndex(dsn, "@"); at > i {
			cred := dsn[i+3 : at]
			if user, _, ok := strings.Cut(cred, ":"); ok {
				return dsn[:i+3] + user + ":•••••@" + dsn[at+1:]
			}
		}
	}
	return dsn
}

// listen uses the requested port, or the next free one if it's taken and the port wasn't chosen on purpose.
func listen(addr string, flexible bool) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil || !flexible {
		return ln, err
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
	if edition == "desktop" {
		messageBox(fmt.Sprintf(format, a...), true)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "\n  "+format+"\n\n", a...)
	if runtime.GOOS == "windows" && interactive {
		fmt.Fprintln(os.Stderr, "  Press Enter to close.")
		fmt.Scanln()
	}
	os.Exit(1)
}
