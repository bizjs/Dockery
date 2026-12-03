package service

import (
	"errors"
	"net/http"
	"strconv"

	"api/internal/biz"
	"api/internal/httpapi"

	"github.com/labstack/echo/v5"
)

// UserService owns account CRUD for the Dockery identity system.
// Role is one of admin | write | view; actions on repositories are
// entirely driven by the role, not stored per-row.
type UserService struct {
	users *biz.UserUsecase
	perms *biz.PermissionUsecase
	audit *biz.AuditUsecase
}

func NewUserService(users *biz.UserUsecase, perms *biz.PermissionUsecase, audit *biz.AuditUsecase) *UserService {
	return &UserService{users: users, perms: perms, audit: audit}
}

// --- DTOs ---

type CreateUserRequest struct {
	Username string `json:"username" validate:"required,min=1,max=64"`
	Password string `json:"password" validate:"required,min=8,max=256"`
	Role     string `json:"role" validate:"required,oneof=admin write view"`
}

type UpdateUserRequest struct {
	Role     *string `json:"role,omitempty" validate:"omitempty,oneof=admin write view"`
	Disabled *bool   `json:"disabled,omitempty"`
}

type SetPasswordRequest struct {
	OldPassword string `json:"old_password,omitempty"`
	NewPassword string `json:"new_password" validate:"required,min=8,max=256"`
}

type UserView struct {
	ID        int    `json:"id"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	Disabled  bool   `json:"disabled"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type UserListView struct {
	Items []UserView `json:"items"`
	Total int        `json:"total"`
}

func toUserView(u *biz.User) UserView {
	return UserView{
		ID: u.ID, Username: u.Username, Role: u.Role, Disabled: u.Disabled,
		CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt,
	}
}

// --- Handlers ---

// List — admin-only; middleware enforces. Returns every account.
func (s *UserService) List(ctx *echo.Context) error {
	users, err := s.users.List(ctx.Request().Context())
	if err != nil {
		return httpapi.ErrInternal.WithCause(err)
	}
	items := make([]UserView, 0, len(users))
	for _, u := range users {
		items = append(items, toUserView(u))
	}
	return httpapi.Success(ctx, UserListView{Items: items, Total: len(items)})
}

// Create — admin-only. Username uniqueness is enforced by the DB;
// we surface it as a 409 Conflict.
func (s *UserService) Create(ctx *echo.Context) error {
	var req CreateUserRequest
	if err := httpapi.BindBody(ctx, &req); err != nil {
		return err
	}
	u, err := s.users.Create(ctx.Request().Context(), req.Username, req.Password, req.Role)
	if err != nil {
		switch {
		case errors.Is(err, biz.ErrWeakPassword):
			return httpapi.ErrBadRequest.WithMessage("password too weak")
		case errors.Is(err, biz.ErrPasswordTooLong):
			return httpapi.ErrBadRequest.WithMessage("password exceeds 72 bytes")
		case errors.Is(err, biz.ErrInvalidRole):
			return httpapi.ErrBadRequest.WithMessage("invalid role")
		}
		// Likely unique constraint violation.
		return httpapi.ErrConflict.WithMessage(err.Error())
	}
	s.audit.Write(ctx.Request().Context(), biz.AuditEntry{
		Actor:    sessionUsername(ctx),
		Action:   biz.ActionUserCreated,
		Target:   "user:" + u.Username,
		ClientIP: ctx.RealIP(),
		Success:  true,
		Detail:   map[string]any{"role": u.Role},
	})
	return httpapi.Success(ctx, toUserView(u))
}

// Get — admin-only.
func (s *UserService) Get(ctx *echo.Context) error {
	id, err := userIDFromPath(ctx)
	if err != nil {
		return err
	}
	u, err := s.users.GetByID(ctx.Request().Context(), id)
	if err != nil {
		if errors.Is(err, biz.ErrUserNotFound) {
			return httpapi.ErrNotFound
		}
		return httpapi.ErrInternal.WithCause(err)
	}
	return httpapi.Success(ctx, toUserView(u))
}

// Update — admin-only. Mutates role and/or disabled flag.
func (s *UserService) Update(ctx *echo.Context) error {
	id, err := userIDFromPath(ctx)
	if err != nil {
		return err
	}
	var req UpdateUserRequest
	if err := httpapi.BindBody(ctx, &req); err != nil {
		return err
	}
	if req.Disabled != nil && *req.Disabled && id == sessionUserID(ctx) {
		return httpapi.ErrBadRequest.WithMessage("cannot disable your own account")
	}
	before, after, err := s.users.UpdateAccount(ctx.Request().Context(), id, req.Role, req.Disabled)
	if err != nil {
		switch {
		case errors.Is(err, biz.ErrUserNotFound):
			return httpapi.ErrNotFound
		case errors.Is(err, biz.ErrLastAdmin):
			if req.Role != nil && *req.Role != "admin" {
				return httpapi.ErrBadRequest.WithMessage("cannot demote the last admin")
			}
			return httpapi.ErrBadRequest.WithMessage("cannot disable the last enabled admin")
		case errors.Is(err, biz.ErrInvalidRole):
			return httpapi.ErrBadRequest.WithMessage("invalid role")
		}
		return httpapi.ErrInternal.WithCause(err)
	}
	actor := sessionUsername(ctx)
	ip := ctx.RealIP()

	if before.Role != after.Role {
		s.audit.Write(ctx.Request().Context(), biz.AuditEntry{
			Actor:    actor,
			Action:   biz.ActionUserRoleChanged,
			Target:   "user:" + before.Username,
			ClientIP: ip,
			Success:  true,
			Detail:   map[string]any{"from": before.Role, "to": after.Role},
		})
	}
	if before.Disabled != after.Disabled {
		action := biz.ActionUserEnabled
		if after.Disabled {
			action = biz.ActionUserDisabled
		}
		s.audit.Write(ctx.Request().Context(), biz.AuditEntry{
			Actor:    actor,
			Action:   action,
			Target:   "user:" + before.Username,
			ClientIP: ip,
			Success:  true,
		})
	}
	return httpapi.Success(ctx, toUserView(after))
}

// Delete — admin-only. Removes the account and its repository grants. Refuses to
// delete the caller's own account (common footgun) and refuses to delete
// the last remaining admin account (enforced in biz.UserUsecase.Delete).
func (s *UserService) Delete(ctx *echo.Context) error {
	id, err := userIDFromPath(ctx)
	if err != nil {
		return err
	}
	if id == sessionUserID(ctx) {
		return httpapi.ErrBadRequest.WithMessage("cannot delete your own account")
	}
	// Capture the username before deletion so the audit row has a
	// meaningful target (ID alone isn't useful a year later).
	before, err := s.users.GetByID(ctx.Request().Context(), id)
	if err != nil {
		if errors.Is(err, biz.ErrUserNotFound) {
			return httpapi.ErrNotFound
		}
		return httpapi.ErrInternal.WithCause(err)
	}
	if err := s.users.Delete(ctx.Request().Context(), id); err != nil {
		switch {
		case errors.Is(err, biz.ErrUserNotFound):
			return httpapi.ErrNotFound
		case errors.Is(err, biz.ErrLastAdmin):
			return httpapi.ErrBadRequest.WithMessage("cannot delete the last admin")
		}
		return httpapi.ErrInternal.WithCause(err)
	}
	s.audit.Write(ctx.Request().Context(), biz.AuditEntry{
		Actor:    sessionUsername(ctx),
		Action:   biz.ActionUserDeleted,
		Target:   "user:" + before.Username,
		ClientIP: ctx.RealIP(),
		Success:  true,
	})
	return httpapi.Success(ctx, nil)
}

// SetPassword — session required (not admin-only). Enforces
// "target == caller OR caller.role == admin". Self-service additionally
// requires old_password to match.
func (s *UserService) SetPassword(ctx *echo.Context) error {
	targetID, err := userIDFromPath(ctx)
	if err != nil {
		return err
	}
	var req SetPasswordRequest
	if err := httpapi.BindBody(ctx, &req); err != nil {
		return err
	}

	callerID := sessionUserID(ctx)
	isAdmin := sessionRole(ctx) == "admin"
	if targetID != callerID && !isAdmin {
		return httpapi.ErrForbidden
	}

	// Self-service must prove the old password.
	if targetID == callerID && !isAdmin {
		if req.OldPassword == "" {
			return httpapi.ErrBadRequest.WithMessage("old_password required for self-service change")
		}
		caller, err := s.users.GetByID(ctx.Request().Context(), callerID)
		if err != nil {
			return httpapi.ErrInternal.WithCause(err)
		}
		if _, err := s.users.VerifyCredentials(ctx.Request().Context(), caller.Username, req.OldPassword); err != nil {
			return httpapi.NewError(http.StatusUnauthorized, 40102, "old password incorrect")
		}
	}

	if err := s.users.SetPassword(ctx.Request().Context(), targetID, req.NewPassword); err != nil {
		switch {
		case errors.Is(err, biz.ErrUserNotFound):
			return httpapi.ErrNotFound
		case errors.Is(err, biz.ErrWeakPassword):
			return httpapi.ErrBadRequest.WithMessage("password too weak")
		case errors.Is(err, biz.ErrPasswordTooLong):
			return httpapi.ErrBadRequest.WithMessage("password exceeds 72 bytes")
		}
		return httpapi.ErrInternal.WithCause(err)
	}
	// Resolve target username for the audit row; error here is non-fatal.
	targetName := ""
	if t, err := s.users.GetByID(ctx.Request().Context(), targetID); err == nil {
		targetName = t.Username
	}
	s.audit.Write(ctx.Request().Context(), biz.AuditEntry{
		Actor:    sessionUsername(ctx),
		Action:   biz.ActionUserPasswordChanged,
		Target:   "user:" + targetName,
		ClientIP: ctx.RealIP(),
		Success:  true,
		Detail:   map[string]any{"self_service": targetID == callerID && !isAdmin},
	})
	return httpapi.Success(ctx, nil)
}

// userIDFromPath parses {id} as a positive integer.
func userIDFromPath(ctx *echo.Context) (int, error) {
	raw := ctx.Param("id")
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, httpapi.ErrBadRequest.WithMessage("invalid user id")
	}
	return id, nil
}

// PermissionService manages repo_permissions rows for write/view users.
// Admins bypass this table entirely; attempting to grant a permission
// to an admin is an error.
type PermissionService struct {
	perms *biz.PermissionUsecase
	users *biz.UserUsecase
	audit *biz.AuditUsecase
}

func NewPermissionService(perms *biz.PermissionUsecase, users *biz.UserUsecase, audit *biz.AuditUsecase) *PermissionService {
	return &PermissionService{perms: perms, users: users, audit: audit}
}

// --- DTOs ---

// GrantPermissionsRequest allows an admin to add multiple patterns in a
// single round-trip. The server splits the list into one row per pattern
// and returns the rows that were actually inserted (duplicates on the
// unique (user_id, repo_pattern) index are silently skipped).
type GrantPermissionsRequest struct {
	RepoPatterns []string `json:"repo_patterns" validate:"required,min=1,max=64,dive,required,min=1,max=256"`
}

type UpdatePermissionRequest struct {
	RepoPattern string `json:"repo_pattern" validate:"required,min=1,max=256"`
}

type PermissionView struct {
	ID          int    `json:"id"`
	UserID      int    `json:"user_id"`
	RepoPattern string `json:"repo_pattern"`
	CreatedAt   int64  `json:"created_at"`
}

type PermissionListView struct {
	Items []PermissionView `json:"items"`
	Total int              `json:"total"`
}

func toPermissionView(p *biz.Permission) PermissionView {
	return PermissionView{
		ID:          p.ID,
		UserID:      p.UserID,
		RepoPattern: p.RepoPattern,
		CreatedAt:   p.CreatedAt,
	}
}

// --- Handlers ---

// ListForUser returns every permission row for a given user (admin-only
// at the route level). Non-existent user → 404.
func (s *PermissionService) ListForUser(ctx *echo.Context) error {
	userID, err := userIDFromPath(ctx)
	if err != nil {
		return err
	}
	if _, err := s.users.GetByID(ctx.Request().Context(), userID); err != nil {
		if errors.Is(err, biz.ErrUserNotFound) {
			return httpapi.ErrNotFound
		}
		return httpapi.ErrInternal.WithCause(err)
	}
	rows, err := s.perms.ListForUser(ctx.Request().Context(), userID)
	if err != nil {
		return httpapi.ErrInternal.WithCause(err)
	}
	items := make([]PermissionView, 0, len(rows))
	for _, p := range rows {
		items = append(items, toPermissionView(p))
	}
	return httpapi.Success(ctx, PermissionListView{Items: items, Total: len(items)})
}

// GrantBatch inserts the given patterns for a user. Duplicates on the
// unique (user_id, repo_pattern) index are silently skipped; the
// response reports only freshly-inserted rows. Targeting an admin
// user is a 400 — admins don't use this table.
func (s *PermissionService) GrantBatch(ctx *echo.Context) error {
	userID, err := userIDFromPath(ctx)
	if err != nil {
		return err
	}
	var req GrantPermissionsRequest
	if err := httpapi.BindBody(ctx, &req); err != nil {
		return err
	}
	rows, err := s.perms.GrantPatterns(ctx.Request().Context(), userID, req.RepoPatterns)
	if err != nil {
		switch {
		case errors.Is(err, biz.ErrUserNotFound):
			return httpapi.ErrNotFound
		case errors.Is(err, biz.ErrAdminNeedsNoPerm):
			return httpapi.ErrBadRequest.WithMessage("admin users do not use repo permissions")
		}
		return httpapi.ErrInternal.WithCause(err)
	}
	items := make([]PermissionView, 0, len(rows))
	patterns := make([]string, 0, len(rows))
	for _, p := range rows {
		items = append(items, toPermissionView(p))
		patterns = append(patterns, p.RepoPattern)
	}
	// Audit only the rows that were actually inserted (duplicates were
	// silently dropped; not worth auditing non-events).
	if len(rows) > 0 {
		target, _ := s.users.GetByID(ctx.Request().Context(), userID)
		targetName := ""
		if target != nil {
			targetName = target.Username
		}
		s.audit.Write(ctx.Request().Context(), biz.AuditEntry{
			Actor:    sessionUsername(ctx),
			Action:   biz.ActionPermissionGranted,
			Target:   "user:" + targetName,
			ClientIP: ctx.RealIP(),
			Success:  true,
			Detail:   map[string]any{"patterns": patterns},
		})
	}
	return httpapi.Success(ctx, PermissionListView{Items: items, Total: len(items)})
}

// Update changes the pattern of an existing row.
func (s *PermissionService) Update(ctx *echo.Context) error {
	id, err := permissionIDFromPath(ctx)
	if err != nil {
		return err
	}
	var req UpdatePermissionRequest
	if err := httpapi.BindBody(ctx, &req); err != nil {
		return err
	}
	if err := s.perms.UpdatePattern(ctx.Request().Context(), id, req.RepoPattern); err != nil {
		switch {
		case errors.Is(err, biz.ErrPermissionNotFound):
			return httpapi.ErrNotFound
		case errors.Is(err, biz.ErrDuplicate):
			return httpapi.ErrConflict.WithMessage("pattern already exists for this user")
		}
		return httpapi.ErrInternal.WithCause(err)
	}
	s.audit.Write(ctx.Request().Context(), biz.AuditEntry{
		Actor:    sessionUsername(ctx),
		Action:   biz.ActionPermissionUpdated,
		Target:   "permission:" + strconv.Itoa(id),
		ClientIP: ctx.RealIP(),
		Success:  true,
		Detail:   map[string]any{"pattern": req.RepoPattern},
	})
	return httpapi.Success(ctx, nil)
}

// Revoke removes a single permission row.
func (s *PermissionService) Revoke(ctx *echo.Context) error {
	id, err := permissionIDFromPath(ctx)
	if err != nil {
		return err
	}
	if err := s.perms.Revoke(ctx.Request().Context(), id); err != nil {
		if errors.Is(err, biz.ErrPermissionNotFound) {
			return httpapi.ErrNotFound
		}
		return httpapi.ErrInternal.WithCause(err)
	}
	s.audit.Write(ctx.Request().Context(), biz.AuditEntry{
		Actor:    sessionUsername(ctx),
		Action:   biz.ActionPermissionRevoked,
		Target:   "permission:" + strconv.Itoa(id),
		ClientIP: ctx.RealIP(),
		Success:  true,
	})
	return httpapi.Success(ctx, nil)
}

// permissionIDFromPath parses the {id} path param as a positive int.
func permissionIDFromPath(ctx *echo.Context) (int, error) {
	raw := ctx.Param("id")
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, httpapi.ErrBadRequest.WithMessage("invalid permission id")
	}
	return id, nil
}
