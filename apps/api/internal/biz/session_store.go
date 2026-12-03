package biz

import (
	"context"
	"maps"

	"github.com/bizjs/kratoscarf/auth/session"
)

// The session manager mutates the sessions it loads. Snapshot them at the
// store boundary so simultaneous requests never share mutable session fields.
type sessionSnapshotStore struct{ session.Store }

func (s sessionSnapshotStore) Get(ctx context.Context, id string) (*session.Session, error) {
	value, err := s.Store.Get(ctx, id)
	if err != nil || value == nil {
		return nil, err
	}
	return snapshotSession(value), nil
}

func (s sessionSnapshotStore) Save(ctx context.Context, value *session.Session) error {
	return s.Store.Save(ctx, snapshotSession(value))
}

func snapshotSession(value *session.Session) *session.Session {
	snapshot := *value
	snapshot.Values = maps.Clone(value.Values)
	return &snapshot
}
