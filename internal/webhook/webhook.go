// Package webhook exposes a localhost-only HTTP endpoint that sends a WhatsApp
// message through Wassap Desktop's already-logged-in WebView2 session.
//
// It is intentionally a thin HTTP layer: it parses and validates the request,
// delegates the actual send to the app (Sender), and maps the outcome to an
// HTTP status code. The page-side automation lives in script.go.
package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Sentinel send errors the app returns so the HTTP layer can map them to
// status codes without importing the app package.
var (
	ErrAccountNotFound = errors.New("webhook: account not found")
	ErrSessionNotOpen  = errors.New("webhook: session not open")
	ErrSendTimeout     = errors.New("webhook: send timed out")
	ErrSendFailed      = errors.New("webhook: send failed")
)

// SendRequest is the POST /send-message body.
type SendRequest struct {
	Account string `json:"account,omitempty"`
	To      string `json:"to"`
	Text    string `json:"text"`
}

// Result is the outcome of one send, returned to the caller as JSON. SentAt
// is an RFC3339 string (not time.Time) so Wails binding generation never has
// to model a time value for this plain HTTP payload.
type Result struct {
	OK      bool   `json:"ok"`
	Account string `json:"account,omitempty"`
	To      string `json:"to,omitempty"`
	SentAt  string `json:"sentAt,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Sender is implemented by the app. SendMessage sends text to to from
// accountID through the live session.
type Sender interface {
	SendMessage(accountID, to, text string) (Result, error)
}

// AccountOption is one selectable account in the docs dropdown and /accounts.
type AccountOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AccountLister is optionally implemented by a Sender that can enumerate the
// configured accounts (used by GET /accounts and the docs page dropdown).
type AccountLister interface {
	Accounts() []AccountOption
}

// Server is the localhost webhook HTTP server.
type Server struct {
	sender  Sender
	version string
	router  chi.Router

	// mu guards the lifecycle fields: Start, Close and Addr may be called
	// from different goroutines (startup, shutdown, diagnostics).
	mu         sync.Mutex
	httpServer *http.Server
	listener   net.Listener
}

// NewServer builds the router. version is reported by the health endpoint.
func NewServer(sender Sender, version string) *Server {
	if version == "" {
		version = "dev"
	}
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	s := &Server{sender: sender, version: version, router: r}
	r.Get("/", s.handleConsole)
	r.Get("/health", s.handleHealth)
	r.Get("/accounts", s.handleAccounts)
	r.Get("/openapi.json", s.handleOpenAPIJSON)
	r.Get("/openapi.yaml", s.handleOpenAPIYAML)
	r.Post("/send-message", s.handleSendMessage)
	return s
}

// Handler returns the chi router (used by tests before Start).
func (s *Server) Handler() http.Handler { return s.router }

// Addr returns the listen address once Start has bound a listener.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil {
		return ""
	}
	return s.listener.Addr().String()
}

// Start binds 127.0.0.1:port and serves in the background. It refuses to
// start twice, so a second call cannot leak the first listener or goroutine.
func (s *Server) Start(port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.httpServer != nil {
		return errors.New("webhook: server already started")
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("webhook: listen %s: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           s.router,
		ReadHeaderTimeout: 5 * time.Second,
	}
	s.listener = ln
	s.httpServer = srv
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("webhook: serve %s: %v", addr, err)
		}
	}()
	log.Printf("webhook: listening on http://%s/send-message", addr)
	return nil
}

// Close gracefully stops the server. It is safe to call repeatedly and
// concurrently with Addr.
func (s *Server) Close() error {
	s.mu.Lock()
	srv := s.httpServer
	s.httpServer = nil
	s.listener = nil
	s.mu.Unlock()
	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"service": "wassap-desktop-webhook",
		"version": s.version,
	})
}

func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	accounts := []AccountOption{}
	if lister, ok := s.sender.(AccountLister); ok && lister != nil {
		if got := lister.Accounts(); got != nil {
			accounts = got
		}
	}
	writeJSON(w, http.StatusOK, accounts)
}

func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	var req SendRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, Result{OK: false, Error: "invalid JSON body"})
		return
	}
	req.To = strings.TrimSpace(req.To)
	req.Account = strings.TrimSpace(req.Account)
	if req.Account == "" {
		writeJSON(w, http.StatusBadRequest, Result{OK: false, Error: "account is required"})
		return
	}
	// A phone number must carry at least one digit: the page-side guards compare
	// digit strings with indexOf, and indexOf("") always matches, so a
	// digit-free "to" would silently disable every verification check.
	if req.To == "" || !strings.ContainsAny(req.To, "0123456789") {
		writeJSON(w, http.StatusBadRequest, Result{OK: false, Error: "to is required and must contain digits"})
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		writeJSON(w, http.StatusBadRequest, Result{OK: false, Error: "text is required"})
		return
	}
	if s.sender == nil {
		writeJSON(w, http.StatusServiceUnavailable, Result{OK: false, Error: "webhook sender not configured"})
		return
	}
	res, err := s.sender.SendMessage(req.Account, req.To, req.Text)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, ErrAccountNotFound):
			status = http.StatusNotFound
		case errors.Is(err, ErrSessionNotOpen):
			status = http.StatusServiceUnavailable
		case errors.Is(err, ErrSendTimeout):
			status = http.StatusGatewayTimeout
		}
		if res.Error == "" {
			res.Error = err.Error()
		}
		res.OK = false
		writeJSON(w, status, res)
		return
	}
	if !res.OK {
		if res.Error == "" {
			res.Error = ErrSendFailed.Error()
		}
		writeJSON(w, http.StatusBadGateway, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
