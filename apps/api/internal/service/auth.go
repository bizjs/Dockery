package service

import (
	"context"
	"errors"
	"net/http"

	"api/internal/biz"

	"github.com/bizjs/kratoscarf/auth/session"
	"github.com/bizjs/kratoscarf/response"
	"github.com/bizjs/kratoscarf/router"
	kratosmiddleware "github.com/go-kratos/kratos/v2/middleware"
)

const sessionUserIDKey = "user_id"

type sessionIdentityKey struct{}

// AuthService handles Web UI sessions. TokenService issues Docker tokens.
type AuthService struct {
	users    *biz.UserUsecase
	audit    *biz.AuditUsecase
	sessions *session.Manager
}

func NewAuthService(users *biz.UserUsecase, audit *biz.AuditUsecase, sessions *session.Manager) *AuthService {
	return &AuthService{users: users, audit: audit, sessions: sessions}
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
func (s *AuthService) Login(ctx *router.Context) error {
	var req LoginRequest
	if err := ctx.Bind(&req); err != nil {
		return err
	}
	clientIP := ctx.ClientIP()
	user, err := s.users.VerifyCredentials(ctx.Context(), req.Username, req.Password)
	if err != nil {
		s.audit.Write(ctx.Context(), biz.AuditEntry{
			Actor:    req.Username,
			Action:   biz.ActionAuthLoginFailure,
			ClientIP: clientIP,
			Success:  false,
		})
		return response.NewBizError(http.StatusUnauthorized, 40101, "invalid credentials")
	}

	sess, err := s.sessions.GetSession(ctx.Context(), ctx.Request())
	if err != nil {
		return response.ErrInternal.WithCause(err)
	}
	sess.Set(sessionUserIDKey, user.ID)
	if err := s.sessions.SaveSession(ctx.Context(), ctx.Response(), sess); err != nil {
		return response.ErrInternal.WithCause(err)
	}

	s.audit.Write(ctx.Context(), biz.AuditEntry{
		Actor:    user.Username,
		Action:   biz.ActionAuthLoginSuccess,
		ClientIP: clientIP,
		Success:  true,
	})
	return ctx.Success(LoginResponse{ID: user.ID, Username: user.Username, Role: user.Role})
}

func (s *AuthService) Logout(ctx *router.Context) error {
	if err := s.sessions.DestroySession(ctx.Context(), ctx.Response(), ctx.Request()); err != nil {
		return response.ErrInternal.WithCause(err)
	}
	return ctx.Success(nil)
}

func (s *AuthService) Me(ctx *router.Context) error {
	user := sessionIdentity(ctx.Context())
	return ctx.Success(MeResponse{ID: user.ID, Username: user.Username, Role: user.Role})
}

// RequireSession resolves the current account once per request so changes to
// its role or state apply on the next request with an existing session.
func (s *AuthService) RequireSession() kratosmiddleware.Middleware {
	unauthorized := response.NewBizError(http.StatusUnauthorized, 40100, "authentication required")
	return func(next kratosmiddleware.Handler) kratosmiddleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			sess := session.FromContext(ctx)
			if sess == nil || sess.IsNew {
				return nil, unauthorized
			}
			value, _ := sess.Get(sessionUserIDKey)
			id, ok := value.(int)
			if !ok || id <= 0 {
				return nil, unauthorized
			}
			user, err := s.users.GetByID(ctx, id)
			if errors.Is(err, biz.ErrUserNotFound) {
				return nil, unauthorized
			}
			if err != nil {
				return nil, response.ErrInternal.WithCause(err)
			}
			if user.Disabled {
				return nil, unauthorized
			}
			return next(context.WithValue(ctx, sessionIdentityKey{}, user), req)
		}
	}
}

// RequireAdmin applies after RequireSession has loaded the current account.
func RequireAdmin() kratosmiddleware.Middleware {
	forbidden := response.NewBizError(http.StatusForbidden, 40300, "admin role required")
	return func(next kratosmiddleware.Handler) kratosmiddleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			if sessionIdentity(ctx).Role != "admin" {
				return nil, forbidden
			}
			return next(ctx, req)
		}
	}
}

func sessionIdentity(ctx context.Context) *biz.User {
	return ctx.Value(sessionIdentityKey{}).(*biz.User)
}

func sessionUserID(ctx *router.Context) int {
	return sessionIdentity(ctx.Context()).ID
}

func sessionRole(ctx *router.Context) string {
	return sessionIdentity(ctx.Context()).Role
}

func sessionUsername(ctx *router.Context) string {
	return sessionIdentity(ctx.Context()).Username
}
