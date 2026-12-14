package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
	"time"

	"api/internal/biz"
	"api/internal/conf"
	"api/internal/httpapi"

	"github.com/labstack/echo/v5"
)

type sessionIdentityKey struct{}

// AuthService handles Web UI sessions. TokenService issues Docker tokens.
type AuthService struct {
	users    *biz.UserUsecase
	audit    *biz.AuditUsecase
	sessions *webSessions
}

func NewAuthService(users *biz.UserUsecase, audit *biz.AuditUsecase, config *conf.Dockery) (*AuthService, func()) {
	sessions, stop := newWebSessions(config.Session)
	return &AuthService{users: users, audit: audit, sessions: sessions}, stop
}

type LoginRequest struct {
	Username string `json:"username" validate:"required,min=1,max=64"`
	Password string `json:"password" validate:"required,min=1,max=256"`
}

type LoginResponse struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

type MeResponse struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

// Login saves the authenticated session before the response commits its headers.
func (s *AuthService) Login(c *echo.Context) error {
	var req LoginRequest
	if err := httpapi.BindBody(c, &req); err != nil {
		return err
	}
	ctx := c.Request().Context()
	clientIP := c.RealIP()
	user, err := s.users.VerifyCredentials(ctx, req.Username, req.Password)
	if err != nil {
		s.audit.Write(ctx, biz.AuditEntry{
			Actor:    req.Username,
			Action:   biz.ActionAuthLoginFailure,
			ClientIP: clientIP,
			Success:  false,
		})
		return httpapi.NewError(http.StatusUnauthorized, 40101, "invalid credentials")
	}

	s.sessions.start(c.Response(), c.Request(), user.ID)
	s.audit.Write(ctx, biz.AuditEntry{
		Actor:    user.Username,
		Action:   biz.ActionAuthLoginSuccess,
		ClientIP: clientIP,
		Success:  true,
	})
	return httpapi.Success(c, LoginResponse{ID: user.ID, Username: user.Username, Role: user.Role})
}

func (s *AuthService) Logout(c *echo.Context) error {
	s.sessions.end(c.Response(), c.Request())
	return httpapi.Success(c, nil)
}

func (s *AuthService) Me(c *echo.Context) error {
	user := sessionIdentity(c.Request().Context())
	return httpapi.Success(c, MeResponse{ID: user.ID, Username: user.Username, Role: user.Role})
}

// RequireSession resolves the current account once per request so changes to
// its role or state apply on the next request with an existing session.
func (s *AuthService) RequireSession(next echo.HandlerFunc) echo.HandlerFunc {
	unauthorized := httpapi.ErrUnauthorized.WithMessage("authentication required")
	return func(c *echo.Context) error {
		request := c.Request()
		id, ok := s.sessions.userID(request)
		if !ok {
			return unauthorized
		}
		user, err := s.users.GetByID(request.Context(), id)
		if errors.Is(err, biz.ErrUserNotFound) {
			return unauthorized
		}
		if err != nil {
			return httpapi.ErrInternal.WithCause(err)
		}
		if user.Disabled {
			s.sessions.deleteCookie(request)
			return unauthorized
		}
		c.SetRequest(request.WithContext(context.WithValue(request.Context(), sessionIdentityKey{}, user)))
		return next(c)
	}
}

// RevokeUserSessions removes all active browser sessions for userID, optionally
// preserving the session identified by keepCookie (used on self-service password change).
func (s *AuthService) RevokeUserSessions(userID int, keepCookie *http.Cookie) {
	if s == nil || s.sessions == nil {
		return
	}
	keepID := ""
	if keepCookie != nil {
		keepID = keepCookie.Value
	}
	s.sessions.revokeUser(userID, keepID)
}

// RequireAdmin applies after RequireSession has loaded the current account.
func RequireAdmin(next echo.HandlerFunc) echo.HandlerFunc {
	forbidden := httpapi.ErrForbidden.WithMessage("admin role required")
	return func(c *echo.Context) error {
		if sessionIdentity(c.Request().Context()).Role != "admin" {
			return forbidden
		}
		return next(c)
	}
}

func sessionIdentity(ctx context.Context) *biz.User {
	return ctx.Value(sessionIdentityKey{}).(*biz.User)
}

func sessionUserID(c *echo.Context) int {
	return sessionIdentity(c.Request().Context()).ID
}

func sessionRole(c *echo.Context) string {
	return sessionIdentity(c.Request().Context()).Role
}

func sessionUsername(c *echo.Context) string {
	return sessionIdentity(c.Request().Context()).Username
}

const sessionSweepInterval = time.Minute

type webSession struct {
	userID    int
	expiresAt time.Time
}

type webSessions struct {
	name   string
	secure bool
	ttl    time.Duration

	mu      sync.Mutex
	entries map[string]webSession
}

func newWebSessions(config conf.DockerySession) (*webSessions, func()) {
	name := config.CookieName
	if name == "" {
		name = "dockery_session"
	}
	ttl := time.Duration(config.TTLHours) * time.Hour
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	sessions := &webSessions{name: name, secure: config.CookieSecure, ttl: ttl, entries: make(map[string]webSession)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(sessionSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				sessions.removeExpired(now)
			}
		}
	}()
	return sessions, func() {
		cancel()
		<-done
	}
}

func (s *webSessions) removeExpired(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, entry := range s.entries {
		if !now.Before(entry.expiresAt) {
			delete(s.entries, id)
		}
	}
}

func (s *webSessions) start(w http.ResponseWriter, r *http.Request, userID int) {
	var token [32]byte
	// crypto/rand either fills the buffer or terminates on Go 1.25+.
	_, _ = rand.Read(token[:])
	id := hex.EncodeToString(token[:])
	now := time.Now()

	s.mu.Lock()
	if previous, err := r.Cookie(s.name); err == nil {
		delete(s.entries, previous.Value)
	}
	s.entries[id] = webSession{userID: userID, expiresAt: now.Add(s.ttl)}
	s.mu.Unlock()

	s.setCookie(w, id, int(s.ttl.Seconds()))
}

func (s *webSessions) userID(r *http.Request) (int, bool) {
	cookie, err := r.Cookie(s.name)
	if err != nil {
		return 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[cookie.Value]
	if !ok || !time.Now().Before(entry.expiresAt) {
		delete(s.entries, cookie.Value)
		return 0, false
	}
	return entry.userID, true
}

func (s *webSessions) deleteCookie(r *http.Request) {
	if cookie, err := r.Cookie(s.name); err == nil {
		s.mu.Lock()
		delete(s.entries, cookie.Value)
		s.mu.Unlock()
	}
}

func (s *webSessions) revokeUser(userID int, keepSessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, entry := range s.entries {
		if entry.userID == userID && id != keepSessionID {
			delete(s.entries, id)
		}
	}
}

func (s *webSessions) end(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(s.name); err == nil {
		s.mu.Lock()
		delete(s.entries, cookie.Value)
		s.mu.Unlock()
	}
	s.setCookie(w, "", -1)
}

func (s *webSessions) setCookie(w http.ResponseWriter, id string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: s.name, Value: id, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})
}
