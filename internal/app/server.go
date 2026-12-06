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
	DB         *sql.DB
	Version    string
	SetupToken string // required to create the Owner account on first run
	Static     fs.FS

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

	// Signed in
	mux.HandleFunc("GET /api/me", s.auth(s.handleMe))
	mux.HandleFunc("POST /api/me/password", s.auth(s.handleChangePassword))
	mux.HandleFunc("GET /api/meta", s.auth(s.handleMeta))
	mux.HandleFunc("GET /api/dashboard", s.auth(s.handleDashboard))

	mux.HandleFunc("GET /api/items", s.auth(s.handleListItems))
	mux.HandleFunc("GET /api/items/lookup", s.auth(s.handleLookup))
	mux.HandleFunc("GET /api/items/{id}", s.auth(s.handleGetItem))
	mux.HandleFunc("POST /api/items", s.auth(s.actionRoute("item.create", nil)))
	mux.HandleFunc("PUT /api/items/{id}", s.auth(s.actionRoute("item.update", withID)))
	mux.HandleFunc("DELETE /api/items/{id}", s.auth(s.actionRoute("item.delete", withID)))
	mux.HandleFunc("POST /api/items/{id}/restore", s.auth(s.handleRestoreItem))

	mux.HandleFunc("POST /api/stock/receive", s.auth(s.actionRoute("stock.receive", nil)))
	mux.HandleFunc("POST /api/stock/issue", s.auth(s.actionRoute("stock.issue", nil)))
	mux.HandleFunc("POST /api/stock/transfer", s.auth(s.actionRoute("stock.transfer", nil)))
	mux.HandleFunc("POST /api/stock/adjust", s.auth(s.actionRoute("stock.adjust", nil)))
	mux.HandleFunc("GET /api/movements", s.auth(s.handleMovements))

	mux.HandleFunc("GET /api/locations", s.auth(s.handleListLocations))
	mux.HandleFunc("POST /api/locations", s.auth(s.handleSaveLocation))
	mux.HandleFunc("PUT /api/locations/{id}", s.auth(s.handleSaveLocation))
	mux.HandleFunc("GET /api/categories", s.auth(s.handleListCategories))
	mux.HandleFunc("POST /api/categories", s.auth(s.handleSaveCategory))
	mux.HandleFunc("PUT /api/categories/{id}", s.auth(s.handleSaveCategory))
	mux.HandleFunc("DELETE /api/categories/{id}", s.auth(s.handleDeleteCategory))

	mux.HandleFunc("GET /api/requests", s.auth(s.handleListRequests))
	mux.HandleFunc("POST /api/requests/{id}/approve", s.auth(s.handleApprove))
	mux.HandleFunc("POST /api/requests/{id}/reject", s.auth(s.handleReject))
	mux.HandleFunc("POST /api/requests/{id}/cancel", s.auth(s.handleCancelRequest))

	mux.HandleFunc("GET /api/users", s.auth(s.handleListUsers))
	mux.HandleFunc("POST /api/users", s.auth(s.handleCreateUser))
	mux.HandleFunc("PUT /api/users/{id}", s.auth(s.handleUpdateUser))
	mux.HandleFunc("POST /api/users/{id}/password", s.auth(s.handleResetPassword))

	mux.HandleFunc("GET /api/audit", s.auth(s.handleAudit))
	mux.HandleFunc("GET /api/settings", s.auth(s.handleGetSettings))
	mux.HandleFunc("PUT /api/settings", s.auth(s.handleSaveSettings))
	mux.HandleFunc("GET /api/backup", s.auth(s.handleBackup))

	mux.HandleFunc("POST /api/import/preview", s.auth(s.handleImportPreview))
	mux.HandleFunc("POST /api/import", s.auth(s.actionRoute("data.import", nil)))
	mux.HandleFunc("GET /api/import/template.xlsx", s.auth(s.handleImportTemplate))
	mux.HandleFunc("GET /api/export/items.xlsx", s.auth(s.handleExportItems))
	mux.HandleFunc("GET /api/export/movements.xlsx", s.auth(s.handleExportMovements))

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

func requirePerm(u *User, key string) error {
	if !u.Can(key) {
		return forbidden("You don't have permission to do this. Ask the Owner for access.")
	}
	return nil
}

func requireOwner(u *User) error {
	if !u.IsOwner {
		return forbidden("Only the Owner can do this.")
	}
	return nil
}
