package biz_test

import (
	"context"
	"testing"

	"api/internal/biz"
)

// fakeUserRepo is a minimal in-memory UserRepo for testing biz logic
// without spinning up ent/SQLite.
type fakeUserRepo struct {
	users []*biz.User
	next  int
}

func (r *fakeUserRepo) Create(_ context.Context, username, hash, role string) (*biz.User, error) {
	r.next++
	u := &biz.User{ID: r.next, Username: username, PasswordHash: hash, Role: role}
	r.users = append(r.users, u)
	return u, nil
}
func (r *fakeUserRepo) GetByUsername(_ context.Context, name string) (*biz.User, error) {
	for _, u := range r.users {
		if u.Username == name {
			return u, nil
		}
	}
	return nil, biz.ErrUserNotFound
}
func (r *fakeUserRepo) GetByID(_ context.Context, id int) (*biz.User, error) {
	for _, u := range r.users {
		if u.ID == id {
			return u, nil
		}
	}
	return nil, biz.ErrUserNotFound
}
func (r *fakeUserRepo) List(_ context.Context) ([]*biz.User, error) { return r.users, nil }
func (r *fakeUserRepo) Count(_ context.Context) (int, error)        { return len(r.users), nil }
func (r *fakeUserRepo) CountEnabledByRole(_ context.Context, role string) (int, error) {
	n := 0
	for _, u := range r.users {
		if u.Role == role && !u.Disabled {
			n++
		}
	}
	return n, nil
}
func (r *fakeUserRepo) SetPassword(_ context.Context, id int, hash string) error {
	for _, u := range r.users {
		if u.ID == id {
			u.PasswordHash = hash
			return nil
		}
	}
	return biz.ErrUserNotFound
}
func (r *fakeUserRepo) UpdateAccount(ctx context.Context, id int, role *string, disabled *bool) (*biz.User, error) {
	for i, current := range r.users {
		if current.ID != id {
			continue
		}
		updated := *current
		if role != nil {
			updated.Role = *role
		}
		if disabled != nil {
			updated.Disabled = *disabled
		}
		r.users[i] = &updated
		return &updated, nil
	}
	return nil, biz.ErrUserNotFound
}
func (r *fakeUserRepo) Delete(_ context.Context, id int) error {
	for i, u := range r.users {
		if u.ID == id {
			r.users = append(r.users[:i], r.users[i+1:]...)
			return nil
		}
	}
	return biz.ErrUserNotFound
}

func TestCreate_RejectsInvalidRole(t *testing.T) {
	u := biz.NewUserUsecase(&fakeUserRepo{})
	_, err := u.Create(context.Background(), "alice", "a-strong-password", "superuser")
	if err != biz.ErrInvalidRole {
		t.Fatalf("got %v", err)
	}
}

func TestDelete_RefusesLastAdmin(t *testing.T) {
	repo := &fakeUserRepo{}
	u := biz.NewUserUsecase(repo)
	ctx := context.Background()
	admin, _ := u.Create(ctx, "admin", "a-strong-password", "admin")

	if err := u.Delete(ctx, admin.ID); err != biz.ErrLastAdmin {
		t.Fatalf("want ErrLastAdmin, got %v", err)
	}
	if n, _ := repo.Count(ctx); n != 1 {
		t.Fatalf("user was deleted despite refusal: count=%d", n)
	}
}
