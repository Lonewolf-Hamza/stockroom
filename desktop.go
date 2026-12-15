package main

// The desktop app: Stockroom in its own window, the way the Windows app (Stockroom.exe) runs.
// The first time, it asks whether to keep the inventory on this computer or to connect to the
// company's Stockroom server, and remembers the answer in desktop.json.

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Lonewolf-Hamza/stockroom/internal/app"
	"github.com/Lonewolf-Hamza/stockroom/web"
)

//go:embed desktop/ui
var desktopFiles embed.FS

// edition is "desktop" in the Windows app build (set with -ldflags "-X main.edition=desktop").
var edition = ""

type desktopConfig struct {
	Mode   string `json:"mode"`             // "local" or "remote"
	Server string `json:"server,omitempty"` // remote: the company server's address
	Share  bool   `json:"share,omitempty"`  // local: let others on the network use it while the app is open
}

type desktopApp struct {
	dataDir string
	base    string // http://127.0.0.1:port, where this window's pages come from

	mu       sync.Mutex
	cfg      desktopConfig
	problem  string
	db       *app.DB
	srv      *app.Server
	handler  http.Handler
	shareLn  net.Listener
	shareURL []string
}

func runDesktop(dataDir string, choose bool) {
	if !singleInstance() {
		return // the window that's already open was brought to the front
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		fatal("Can't create the data folder %s: %v", dataDir, err)
	}
	d := &desktopApp{dataDir: dataDir}
	if b, err := os.ReadFile(d.cfgPath()); err == nil {
		json.Unmarshal(b, &d.cfg)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:47800") // a fixed port keeps the window's saved settings
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		fatal("Can't start: %v", err)
	}
	d.base = fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)
	hs := &http.Server{Handler: d, ReadHeaderTimeout: 10 * time.Second}
	go hs.Serve(ln)

	start := d.base + "/desktop/"
	if !choose {
		start = d.startURL()
	}
	openWindow(start, filepath.Join(dataDir, "window"))

	hs.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopSharing()
	if d.db != nil {
		d.db.Close()
	}
}

func (d *desktopApp) cfgPath() string { return filepath.Join(d.dataDir, "desktop.json") }

func (d *desktopApp) save() error {
	b, _ := json.MarshalIndent(d.cfg, "", "  ")
	return os.WriteFile(d.cfgPath(), b, 0o600)
}

// startURL is where the window opens: the inventory, the company server, or the welcome screen.
func (d *desktopApp) startURL() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch d.cfg.Mode {
	case "local":
		if err := d.startLocal(); err != nil {
			d.problem = "Stockroom couldn't open its data on this computer: " + err.Error()
			break
		}
		return d.localURL()
	case "remote":
		if _, err := checkServer(d.cfg.Server); err != nil {
			d.problem = err.Error()
			break
		}
		return d.cfg.Server
	}
	return d.base + "/desktop/"
}

func (d *desktopApp) localURL() string {
	if d.srv.SetupToken != "" {
		return d.base + "/setup?token=" + d.srv.SetupToken
	}
	return d.base + "/"
}

// startLocal opens the database on this computer (once) and, if chosen, shares it on the network.
func (d *desktopApp) startLocal() error {
	if d.db == nil {
		conf := loadConf(d.dataDir)
		dsn := pick("", "DB", conf, filepath.Join(d.dataDir, "stockroom.db"))
		db, err := app.Open(dsn)
		if err != nil {
			return err
		}
		d.db = db
		d.srv = &app.Server{DB: db, Version: version, Static: web.Static}
		d.srv.PhoneURLs = func() []string { // only while sharing on the network is on
			d.mu.Lock()
			defer d.mu.Unlock()
			return append([]string(nil), d.shareURL...)
		}
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM users WHERE is_owner=1`).Scan(&n)
		if n == 0 {
			d.srv.SetupToken = randomHex(16)
		}
		d.handler = d.srv.Handler()
	}
	if d.cfg.Share && d.shareLn == nil {
		conf := loadConf(d.dataDir)
		addr := pick("", "ADDR", conf, ":8080")
		ln, err := listen(addr, conf["ADDR"] == "")
		if err != nil {
			return fmt.Errorf("can't share on the network: %v", err)
		}
		d.shareLn = ln
		port := ln.Addr().(*net.TCPAddr).Port
		d.shareURL = nil
		for _, ip := range lanIPs() {
			d.shareURL = append(d.shareURL, fmt.Sprintf("http://%s:%d/", ip, port))
		}
		go (&http.Server{Handler: d.handler, ReadHeaderTimeout: 10 * time.Second}).Serve(ln)
	}
	if !d.cfg.Share {
		d.stopSharing()
	}
	return nil
}

func (d *desktopApp) stopSharing() {
	if d.shareLn != nil {
		d.shareLn.Close()
		d.shareLn, d.shareURL = nil, nil
	}
}

// normalizeServer turns what people type ("192.168.1.20:8080", "stockroom.company.local") into a URL.
func normalizeServer(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("Type the address of your company's Stockroom.")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("That doesn't look like an address. It looks like 192.168.1.20:8080 or stockroom.yourcompany.local")
	}
	return u.Scheme + "://" + u.Host + "/", nil
}

var statusClient = &http.Client{Timeout: 5 * time.Second}

// checkServer makes sure a Stockroom answers at addr. It returns the address that worked: when no port
// was given and nothing answers, it also tries Stockroom's usual port, 8080.
func checkServer(addr string) (string, error) {
	try := func(base string) error {
		resp, err := statusClient.Get(base + "api/status")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var st struct {
			Version *string `json:"version"`
		}
		if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&st) != nil || st.Version == nil {
			return errNotStockroom
		}
		return nil
	}
	err := try(addr)
	if err == nil {
		return addr, nil
	}
	if u, perr := url.Parse(addr); perr == nil && u.Port() == "" && u.Scheme == "http" && err != errNotStockroom {
		alt := "http://" + u.Hostname() + ":8080/"
		if try(alt) == nil {
			return alt, nil
		}
	}
	if err == errNotStockroom {
		return "", fmt.Errorf("Something answered at %s, but it isn't Stockroom. Check the address with your Admin.", strings.TrimSuffix(addr, "/"))
	}
	return "", fmt.Errorf("Can't reach Stockroom at %s. Check that this computer is on the office network (or VPN) and that the Stockroom server is on.", strings.TrimSuffix(addr, "/"))
}

var errNotStockroom = errors.New("not stockroom")

func (d *desktopApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Only this computer's window may use these pages (stops other websites using a DNS trick).
	host, _, _ := net.SplitHostPort(r.Host)
	if host != "127.0.0.1" && host != "localhost" {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/desktop/") {
		d.serveDesktop(w, r)
		return
	}
	d.mu.Lock()
	h := d.handler
	local := d.cfg.Mode == "local"
	d.mu.Unlock()
	if h == nil || !local {
		http.Redirect(w, r, "/desktop/", http.StatusFound)
		return
	}
	h.ServeHTTP(w, r)
}

func (d *desktopApp) serveDesktop(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	path := strings.TrimPrefix(r.URL.Path, "/desktop/")
	if !strings.HasPrefix(path, "api/") {
		if path == "" {
			path = "index.html"
		}
		sub, _ := fs.Sub(desktopFiles, "desktop/ui")
		http.ServeFileFS(w, r, sub, path)
		return
	}
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	if r.Method != http.MethodGet && r.Header.Get("X-Stockroom") != "1" {
		reply(403, map[string]string{"error": "Not allowed."})
		return
	}
	switch r.Method + " " + path {
	case "GET api/state":
		d.mu.Lock()
		defer d.mu.Unlock()
		reply(200, map[string]any{"mode": d.cfg.Mode, "server": d.cfg.Server, "share": d.cfg.Share,
			"problem": d.problem, "share_urls": d.shareURL, "version": version, "data": d.dataDir})
	case "POST api/local":
		var in struct{ Share bool }
		json.NewDecoder(r.Body).Decode(&in)
		d.mu.Lock()
		defer d.mu.Unlock()
		prev := d.cfg
		d.cfg = desktopConfig{Mode: "local", Share: in.Share}
		if err := d.startLocal(); err != nil {
			d.cfg = prev
			reply(400, map[string]string{"error": err.Error()})
			return
		}
		d.problem = ""
		d.save()
		reply(200, map[string]any{"go": d.localURL(), "share_urls": d.shareURL})
	case "POST api/remote":
		var in struct{ Server string }
		json.NewDecoder(r.Body).Decode(&in)
		addr, err := normalizeServer(in.Server)
		if err == nil {
			addr, err = checkServer(addr)
		}
		if err != nil {
			reply(400, map[string]string{"error": err.Error()})
			return
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		d.stopSharing()
		d.cfg = desktopConfig{Mode: "remote", Server: addr}
		d.problem = ""
		d.save()
		reply(200, map[string]any{"go": addr})
	default:
		reply(404, map[string]string{"error": "Not found."})
	}
}
