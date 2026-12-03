package service

import (
	"context"
	"errors"
	"net/http"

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
			return unauthorized
		}
		c.SetRequest(request.WithContext(context.WithValue(request.Context(), sessionIdentityKey{}, user)))
		return next(c)
	}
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
