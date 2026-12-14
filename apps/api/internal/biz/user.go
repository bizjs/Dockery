package biz

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"api/internal/util/scope"

	"golang.org/x/crypto/bcrypt"
)

// User is the biz-layer representation of a Dockery account.
// Fields match the ent schema (internal/data/ent/schema/user.go) but
// biz never imports ent directly — data/ is the adapter.
type User struct {
	ID           int
	Username     string
	PasswordHash string
	Role         string // "admin" | "write" | "view"
	Disabled     bool
	CreatedAt    int64
	UpdatedAt    int64
}

// UserRepo is the data-layer contract UserUsecase depends on.
// Implemented in internal/data/user.go.
type UserRepo interface {
	Create(ctx context.Context, username, passwordHash, role string) (*User, error)
	GetByUsername(ctx context.Context, username string) (*User, error)
	GetByID(ctx context.Context, id int) (*User, error)
	List(ctx context.Context) ([]*User, error)
	Count(ctx context.Context) (int, error)
	CountEnabledByRole(ctx context.Context, role string) (int, error)
	SetPassword(ctx context.Context, id int, passwordHash string) error
	UpdateAccount(ctx context.Context, id int, role *string, disabled *bool) (*User, error)
	Delete(ctx context.Context, id int) error
}

// Sentinel errors.
var (
	ErrUserNotFound       = errors.New("user: not found")
	ErrInvalidCredentials = errors.New("user: invalid credentials")
	ErrAdminPasswordUnset = errors.New("user: admin password required on first launch (set DOCKERY_ADMIN_PASSWORD env or dockery.admin.password in config)")
	ErrWeakPassword       = errors.New("user: password must be at least 8 characters")
	ErrPasswordTooLong    = bcrypt.ErrPasswordTooLong
	ErrInvalidRole        = errors.New("user: role must be one of admin/write/view")
	ErrLastAdmin          = errors.New("user: cannot remove the last enabled admin account")
)

// UserUsecase owns password hashing, credential verification, and the
// first-boot admin bootstrap.
type UserUsecase struct {
	repo    UserRepo
	adminMu sync.Mutex // serializes the last-admin check with account mutations
}

func NewUserUsecase(repo UserRepo) *UserUsecase {
	return &UserUsecase{repo: repo}
}

// EnsureAdmin creates the first admin account if the users table is
// empty. Called exactly once on each container start, before the HTTP
// server accepts traffic. A no-op on subsequent boots.
func (u *UserUsecase) EnsureAdmin(ctx context.Context, username, password string) error {
	if username == "" {
		username = "admin"
	}
	n, err := u.repo.Count(ctx)
	if err != nil {
		return fmt.Errorf("ensure admin: count: %w", err)
	}
	if n > 0 {
		return nil
	}
	if password == "" {
		return ErrAdminPasswordUnset
	}
	if len(password) < 8 {
		return ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("bcrypt: %w", err)
	}
	if _, err := u.repo.Create(ctx, username, string(hash), "admin"); err != nil {
		return fmt.Errorf("ensure admin: create: %w", err)
	}
	return nil
}

// Create provisions a new user; hashes password via bcrypt.
func (u *UserUsecase) Create(ctx context.Context, username, password, role string) (*User, error) {
	if !isValidRole(role) {
		return nil, ErrInvalidRole
	}
	if len(password) < 8 {
		return nil, ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return u.repo.Create(ctx, username, string(hash), role)
}

// VerifyCredentials checks username+password via bcrypt. Returns the
// user on success, ErrInvalidCredentials on any failure (wrong user,
// wrong password, or disabled account) — the caller cannot distinguish
// these cases, foiling username enumeration.
func (u *UserUsecase) VerifyCredentials(ctx context.Context, username, password string) (*User, error) {
	if len(password) > 72 {
		return nil, ErrInvalidCredentials
	}
	user, err := u.repo.GetByUsername(ctx, username)
	if err != nil {
		// Run bcrypt against a dummy hash to keep timing flat; otherwise
		// missing-user would respond noticeably faster than wrong-pass.
		_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(password))
		return nil, ErrInvalidCredentials
	}
	if user.Disabled {
		_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(password))
		return nil, ErrInvalidCredentials
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}
	return user, nil
}

// GetByID / List / Count are pass-throughs used by CLI and admin endpoints.
func (u *UserUsecase) GetByID(ctx context.Context, id int) (*User, error) {
	return u.repo.GetByID(ctx, id)
}

func (u *UserUsecase) GetByUsername(ctx context.Context, username string) (*User, error) {
	return u.repo.GetByUsername(ctx, username)
}

func (u *UserUsecase) List(ctx context.Context) ([]*User, error) {
	return u.repo.List(ctx)
}

// SetPassword replaces a user's password (admin-reset flow — no old
// password check. Self-service password change is handled at the
// service layer with an extra VerifyCredentials step).
func (u *UserUsecase) SetPassword(ctx context.Context, id int, newPassword string) error {
	if len(newPassword) < 8 {
		return ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return u.repo.SetPassword(ctx, id, string(hash))
}

func (u *UserUsecase) UpdateAccount(ctx context.Context, id int, role *string, disabled *bool) (before, after *User, err error) {
	if role != nil && !isValidRole(*role) {
		return nil, nil, ErrInvalidRole
	}
	u.adminMu.Lock()
	defer u.adminMu.Unlock()
	before, err = u.repo.GetByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if role == nil && disabled == nil {
		return before, before, nil
	}
	removesAdmin := (role != nil && *role != "admin") || (disabled != nil && *disabled)
	if before.Role == "admin" && !before.Disabled && removesAdmin {
		if err := u.ensureNotLastAdmin(ctx); err != nil {
			return nil, nil, err
		}
	}
	after, err = u.repo.UpdateAccount(ctx, id, role, disabled)
	return before, after, err
}

func (u *UserUsecase) Delete(ctx context.Context, id int) error {
	u.adminMu.Lock()
	defer u.adminMu.Unlock()
	target, err := u.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if target.Role == "admin" && !target.Disabled {
		if err := u.ensureNotLastAdmin(ctx); err != nil {
			return err
		}
	}
	return u.repo.Delete(ctx, id)
}

// ensureNotLastAdmin runs under adminMu for mutations to an enabled admin.
func (u *UserUsecase) ensureNotLastAdmin(ctx context.Context) error {
	n, err := u.repo.CountEnabledByRole(ctx, "admin")
	if err != nil {
		return err
	}
	if n <= 1 {
		return ErrLastAdmin
	}
	return nil
}

func isValidRole(r string) bool {
	switch r {
	case "admin", "write", "view":
		return true
	}
	return false
}

// dummyHash is a valid bcrypt hash used only to equalise timing when
// the target username does not exist. The underlying plaintext ("") is
// not relevant because CompareHashAndPassword runs the full cost
// regardless; what matters is that the hash parses and triggers real
// bcrypt work.
const dummyHash = "$2a$10$CwTycUXWue0Thq9StjUM0uJ8yB8KQJLOmfoAZM7iOk9oQlNVcCvqO"

// Permission is the biz-layer representation of a repo_permissions row.
type Permission struct {
	ID          int
	UserID      int
	RepoPattern string
	CreatedAt   int64
}

// PermissionRepo is the data-layer contract for repo_permissions.
type PermissionRepo interface {
	ListForUser(ctx context.Context, userID int) ([]*Permission, error)
	ListPatternsForUser(ctx context.Context, userID int) ([]string, error)
	CreateOne(ctx context.Context, userID int, pattern string) (*Permission, error)
	DeleteByID(ctx context.Context, id int) error
	UpdatePattern(ctx context.Context, id int, pattern string) error
}

var (
	ErrPermissionNotFound = errors.New("permission: not found")
	ErrDuplicate          = errors.New("permission: (user, pattern) already exists")
	ErrAdminNeedsNoPerm   = errors.New("permission: admin users do not use repo_permissions")
)

// PermissionUsecase owns repo_permissions CRUD and the scope-matching
// decision that backs every /token issuance.
type PermissionUsecase struct {
	permRepo PermissionRepo
	userRepo UserRepo
}

func NewPermissionUsecase(permRepo PermissionRepo, userRepo UserRepo) *PermissionUsecase {
	return &PermissionUsecase{permRepo: permRepo, userRepo: userRepo}
}

// GrantPatterns adds multiple patterns for a user in one call. Duplicates
// (same user + pattern) are silently skipped so the operation is
// idempotent from the caller's perspective. Returns the rows that were
// actually inserted.
//
// Granting patterns to an admin is rejected — admins bypass this table.
func (u *PermissionUsecase) GrantPatterns(ctx context.Context, userID int, patterns []string) ([]*Permission, error) {
	target, err := u.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if target.Role == "admin" {
		return nil, ErrAdminNeedsNoPerm
	}
	inserted := make([]*Permission, 0, len(patterns))
	for _, p := range dedupe(patterns) {
		p = trimSpace(p)
		if p == "" {
			continue
		}
		row, err := u.permRepo.CreateOne(ctx, userID, p)
		if err != nil {
			if errors.Is(err, ErrDuplicate) {
				continue
			}
			return inserted, fmt.Errorf("grant %q: %w", p, err)
		}
		inserted = append(inserted, row)
	}
	return inserted, nil
}

func (u *PermissionUsecase) ListForUser(ctx context.Context, userID int) ([]*Permission, error) {
	return u.permRepo.ListForUser(ctx, userID)
}

func (u *PermissionUsecase) Revoke(ctx context.Context, permissionID int) error {
	return u.permRepo.DeleteByID(ctx, permissionID)
}

func (u *PermissionUsecase) UpdatePattern(ctx context.Context, permissionID int, pattern string) error {
	return u.permRepo.UpdatePattern(ctx, permissionID, pattern)
}

// ResolveAccess is the hot path taken by /token for every request:
// load the user's patterns once, then intersect each requested scope
// with the role's permitted actions. Admin users short-circuit the DB
// lookup entirely.
func (u *PermissionUsecase) ResolveAccess(ctx context.Context, user *User, requested []scope.Scope) ([]scope.Scope, error) {
	var patterns []string
	if user.Role != "admin" {
		var err error
		patterns, err = u.permRepo.ListPatternsForUser(ctx, user.ID)
		if err != nil {
			return nil, err
		}
	}
	out := make([]scope.Scope, 0, len(requested))
	for _, r := range requested {
		granted := scope.Match(scope.Role(user.Role), patterns, r)
		out = append(out, scope.Scope{Type: r.Type, Name: r.Name, Actions: granted})
	}
	return out, nil
}

func dedupe(xs []string) []string {
	seen := make(map[string]struct{}, len(xs))
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		if _, ok := seen[x]; ok {
			continue
		}
		seen[x] = struct{}{}
		out = append(out, x)
	}
	return out
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}
