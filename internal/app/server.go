package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Server struct {
	DB         *DB
	Version    string
	SetupToken string // required to create the Owner account on first run
	TrustProxy bool   // behind a reverse proxy (IIS, nginx, Caddy): trust X-Forwarded-For / -Proto
	Static     fs.FS
	PhoneURLs  func() []string // addresses phones on the network can use, when opened on this computer

	mu         sync.Mutex
	loginFails map[string][]time.Time
}

// apiError is an error with an HTTP status and a message meant for the person using the app.
type apiError struct {
	Status int
	Msg    string
}

func (e *apiError) Error() string { return e.Msg }

func bad(msg string) error       { return &apiError{http.StatusBadRequest, msg} }
func forbidden(msg string) error { return &apiError{http.StatusForbidden, msg} }
func notFound(msg string) error  { return &apiError{http.StatusNotFound, msg} }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		writeJSON(w, ae.Status, map[string]string{"error": ae.Msg})
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found."})
		return
	}
	log.Printf("error: %v", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Something went wrong on the server. Please try again."})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<20))
	if err := dec.Decode(v); err != nil {
		return bad("The request could not be read.")
	}
	return nil
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, notFound("Not found.")
	}
	return id, nil
}

type handler func(w http.ResponseWriter, r *http.Request, u *User) error

// Handler builds the HTTP routes.
func (s *Server) Handler() http.Handler {
	if s.loginFails == nil {
		s.loginFails = map[string][]time.Time{}
	}
	mux := http.NewServeMux()

	// Public
	mux.HandleFunc("GET /api/status", s.wrapPublic(s.handleStatus))
	mux.HandleFunc("POST /api/setup", s.wrapPublic(s.handleSetup))
	mux.HandleFunc("POST /api/login", s.wrapPublic(s.handleLogin))
	mux.HandleFunc("POST /api/logout", s.wrapPublic(s.handleLogout))
	mux.HandleFunc("POST /api/recover/questions", s.wrapPublic(s.handleRecoverQuestions))
	mux.HandleFunc("POST /api/recover", s.wrapPublic(s.handleRecover))

	// Signed in, not tied to a project
	mux.HandleFunc("GET /api/me", s.auth(s.handleMe))
	mux.HandleFunc("POST /api/me/password", s.auth(s.handleChangePassword))
	mux.HandleFunc("GET /api/me/security", s.auth(s.handleGetSecurity))
	mux.HandleFunc("PUT /api/me/security", s.auth(s.handleSaveSecurity))
	mux.HandleFunc("GET /api/projects", s.auth(s.handleListProjects))
	mux.HandleFunc("POST /api/projects", s.auth(s.handleCreateProject))
	mux.HandleFunc("GET /api/users", s.auth(s.handleListUsers))
	mux.HandleFunc("POST /api/users", s.auth(s.handleCreateUser))
	mux.HandleFunc("PUT /api/users/{id}", s.auth(s.handleUpdateUser))
	mux.HandleFunc("POST /api/users/{id}/password", s.auth(s.handleResetPassword))
	mux.HandleFunc("GET /api/audit", s.auth(s.handleAuditAll))
	mux.HandleFunc("GET /api/backup", s.auth(s.handleBackup))
	mux.HandleFunc("GET /api/phone", s.auth(s.handlePhone))
	mux.HandleFunc("GET /api/qr", s.auth(s.handleQR))

	// Inside one project: /api/p/{pid}/...
	p := func(method, path string, h projHandler) {
		mux.HandleFunc(method+" /api/p/{pid}"+path, s.proj(h))
	}
	p("GET", "/project", s.handleGetProject)
	p("PUT", "/project", s.handleSaveProject)
	p("GET", "/logo", s.handleGetLogo)
	p("POST", "/logo", s.handleUploadLogo)
	p("DELETE", "/logo", s.handleDeleteLogo)
	p("GET", "/members", s.handleListMembers)
	p("POST", "/members", s.handleAddMember)
	p("PUT", "/members/{uid}", s.handleUpdateMember)
	p("DELETE", "/members/{uid}", s.handleRemoveMember)
	p("GET", "/audit", s.handleAudit)
	p("GET", "/meta", s.handleMeta)
	p("GET", "/dashboard", s.handleDashboard)

	p("GET", "/items", s.handleListItems)
	p("GET", "/items/lookup", s.handleLookup)
	p("GET", "/items/{id}", s.handleGetItem)
	p("POST", "/items", s.actionRoute("item.create", nil))
	p("PUT", "/items/{id}", s.actionRoute("item.update", withID))
	p("DELETE", "/items/{id}", s.actionRoute("item.delete", withID))
	p("POST", "/items/{id}/restore", s.handleRestoreItem)
	p("POST", "/items/{id}/assign", s.actionRoute("asset.assign", withID))

	p("POST", "/stock/receive", s.actionRoute("stock.receive", nil))
	p("POST", "/stock/issue", s.actionRoute("stock.issue", nil))
	p("POST", "/stock/transfer", s.actionRoute("stock.transfer", nil))
	p("POST", "/stock/adjust", s.actionRoute("stock.adjust", nil))
	p("GET", "/movements", s.handleMovements)

	p("GET", "/tickets", needs("faults", s.handleListTickets))
	p("POST", "/tickets", needs("faults", s.handleCreateTicket))
	p("PUT", "/tickets/{id}", needs("faults", s.handleUpdateTicket))

	p("GET", "/employees", s.handleListEmployees)
	p("POST", "/employees", s.handleSaveEmployee)
	p("PUT", "/employees/{id}", s.handleSaveEmployee)

	p("GET", "/locations", s.handleListLocations)
	p("POST", "/locations", needs("locations", s.handleSaveLocation))
	p("PUT", "/locations/{id}", needs("locations", s.handleSaveLocation))
	p("GET", "/categories", s.handleListCategories)
	p("POST", "/categories", s.handleSaveCategory)
	p("PUT", "/categories/{id}", s.handleSaveCategory)
	p("DELETE", "/categories/{id}", s.handleDeleteCategory)

	p("GET", "/requests", s.handleListRequests)
	p("POST", "/requests/{id}/approve", s.handleApprove)
	p("POST", "/requests/{id}/reject", s.handleReject)
	p("POST", "/requests/{id}/cancel", s.handleCancelRequest)

	p("GET", "/contacts", needs("invoices", s.handleListContacts))
	p("POST", "/contacts", needs("invoices", s.handleSaveContact))
	p("PUT", "/contacts/{id}", needs("invoices", s.handleSaveContact))
	p("GET", "/invoices", needs("invoices", s.handleListInvoices))
	p("GET", "/invoices/{id}", needs("invoices", s.handleGetInvoice))
	p("POST", "/invoices", needs("invoices", s.handleSaveInvoice))
	p("PUT", "/invoices/{id}", needs("invoices", s.handleSaveInvoice))
	p("DELETE", "/invoices/{id}", needs("invoices", s.handleDeleteInvoice))
	p("POST", "/invoices/{id}/issue", needs("invoices", s.actionRoute("invoice.issue", withID)))
	p("POST", "/invoices/{id}/void", needs("invoices", s.actionRoute("invoice.void", withID)))
	p("POST", "/invoices/{id}/paid", needs("invoices", s.handleInvoicePaid))

	p("POST", "/import/preview", s.handleImportPreview)
	p("POST", "/import", s.actionRoute("data.import", nil))
	p("GET", "/import/template.xlsx", s.handleImportTemplate)
	p("GET", "/export/items.xlsx", s.handleExportItems)
	p("GET", "/export/movements.xlsx", s.handleExportMovements)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Unknown address."})
	})

	// The web app. Unknown paths fall back to index.html so links into the app work.
	files := http.FileServer(http.FS(s.Static))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" || !fileExists(s.Static, p) {
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			w.Header().Set("Cache-Control", "no-cache")
			files.ServeHTTP(w, r2)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})

	return securityHeaders(mux)
}

func fileExists(f fs.FS, p string) bool {
	st, err := fs.Stat(f, p)
	return err == nil && !st.IsDir()
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// csrfOK requires a custom header on every change. Browsers won't send it cross-site without permission.
func csrfOK(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	return r.Header.Get("X-Stockroom") == "1"
}

func (s *Server) wrapPublic(h func(w http.ResponseWriter, r *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !csrfOK(r) {
			writeErr(w, forbidden("Missing request header."))
			return
		}
		if err := h(w, r); err != nil {
			writeErr(w, err)
		}
	}
}

func (s *Server) auth(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !csrfOK(r) {
			writeErr(w, forbidden("Missing request header."))
			return
		}
		u, err := s.sessionUser(r)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Please sign in."})
			return
		}
		if err := h(w, r, u); err != nil {
			writeErr(w, err)
		}
	}
}

type projHandler func(w http.ResponseWriter, r *http.Request, a *Access) error

// proj signs the person in and works out their access to the project in the address.
func (s *Server) proj(h projHandler) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request, u *User) error {
		pid, err := pathID(r, "pid")
		if err != nil {
			return err
		}
		a, err := loadAccess(s.DB, u, pid)
		if err != nil {
			return err
		}
		return h(w, r, a)
	})
}

func requirePerm(a *Access, key string) error {
	if !a.Can(key) {
		return forbidden("You don't have permission to do this. Ask your manager for access.")
	}
	return nil
}

func requireAdmin(u *User) error {
	if !u.IsAdmin {
		return forbidden("Only the Admin can do this.")
	}
	return nil
}

// requireFull: the project manager or the Admin.
func requireFull(a *Access) error {
	if !a.Full() {
		return forbidden("Only the project manager or the Admin can do this.")
	}
	return nil
}
