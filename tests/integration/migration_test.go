package integration

import (
	"database/sql"
	_ "embed"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"dockery-tests/testkit"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed testdata/pre_system_settings.sql
var preSystemSettingsSQL string

const legacyAdmin = "before-upgrade"
const preventOverwriteKey = "registry.prevent_tag_overwrite"

type migratedPolicy struct {
	Prevent bool   `json:"prevent_tag_overwrite"`
	Version int    `json:"version"`
	Actor   string `json:"updated_by"`
}

type persistedSetting struct {
	Value   string
	Version int
	Actor   string
}

func TestStartupMigratesLegacySQLiteDatabase(t *testing.T) {
	f := newFixture(t, noUpstream)
	path := filepath.Join(f.dir, "dockery.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, preSystemSettingsSQL); err != nil {
		t.Fatalf("create historical fixture: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE name = 'system_settings'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("legacy fixture already has system_settings: count=%d err=%v", count, err)
	}

	stop := f.start(t, "")
	api := testkit.NewClient(t, "http://"+f.address)
	legacyAccount := testkit.User{ID: 41, Username: legacyAdmin, Role: "admin"}
	if got := testkit.Login(t, api, legacyAdmin, testkit.AdminPassword); got != legacyAccount {
		t.Fatalf("legacy account changed after migration: %+v", got)
	}
	grants := testkit.Data[permissionList](t, api.Send(t, http.MethodGet, "/api/users/42/permissions", nil, nil, http.StatusOK)).Items
	if len(grants) != 1 || grants[0] != (permission{ID: 7, Pattern: "legacy/*"}) {
		t.Fatalf("legacy permission changed after migration: %+v", grants)
	}
	policy := testkit.Data[migratedPolicy](t, api.Send(t, http.MethodGet, guardPolicyPath, nil, nil, http.StatusOK))
	if policy.Prevent || policy.Version != 0 {
		t.Fatalf("expected a virtual default policy after upgrade: %+v", policy)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM system_settings").Scan(&count); err != nil || count != 0 {
		t.Fatalf("migrated settings table must exist without default rows: count=%d err=%v", count, err)
	}
	updated := testkit.Data[migratedPolicy](t, api.Send(t, http.MethodPatch, guardPolicyPath, map[string]any{
		"version": 0, "prevent_tag_overwrite": true,
	}, nil, http.StatusOK))
	if updated != (migratedPolicy{Prevent: true, Version: 1, Actor: legacyAdmin}) {
		t.Fatalf("first administrator change after upgrade: %+v", updated)
	}
	beforeRestart := readPersistedPolicy(t, db)
	if beforeRestart != (persistedSetting{Value: "true", Version: 1, Actor: legacyAdmin}) {
		t.Fatalf("unexpected persisted policy after upgrade: %+v", beforeRestart)
	}

	const insert = "INSERT INTO system_settings (key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)"
	_, err = db.ExecContext(ctx, insert, preventOverwriteKey, "true")
	assertSQLiteConstraint(t, err, sqlite3.SQLITE_CONSTRAINT_UNIQUE)
	if _, err := db.ExecContext(ctx, insert, "registry.example_future_setting", `{"enabled":true}`); err != nil {
		t.Fatalf("distinct setting key should be accepted: %v", err)
	}
	_, err = db.ExecContext(ctx, "UPDATE system_settings SET version = 0 WHERE key = ?", preventOverwriteKey)
	assertSQLiteConstraint(t, err, sqlite3.SQLITE_CONSTRAINT_CHECK)

	stop()
	f.start(t, "")
	api = testkit.NewClient(t, "http://"+f.address)
	if got := testkit.Login(t, api, legacyAdmin, testkit.AdminPassword); got != legacyAccount {
		t.Fatalf("legacy account changed after a second startup: %+v", got)
	}
	if got := testkit.Data[migratedPolicy](t, api.Send(t, http.MethodGet, guardPolicyPath, nil, nil, http.StatusOK)); got != updated {
		t.Fatalf("restarting changed the saved policy: got %+v, want %+v", got, updated)
	}
	if afterRestart := readPersistedPolicy(t, db); afterRestart != beforeRestart {
		t.Fatalf("restarting changed the stored policy: before=%+v after=%+v", beforeRestart, afterRestart)
	}
}

func readPersistedPolicy(t *testing.T, db *sql.DB) persistedSetting {
	t.Helper()
	var setting persistedSetting
	if err := db.QueryRowContext(t.Context(), "SELECT value, version, updated_by FROM system_settings WHERE key = ?", preventOverwriteKey).
		Scan(&setting.Value, &setting.Version, &setting.Actor); err != nil {
		t.Fatalf("read stored registry policy: %v", err)
	}
	return setting
}

func assertSQLiteConstraint(t *testing.T, err error, want int) {
	t.Helper()
	var dbErr *sqlite.Error
	if !errors.As(err, &dbErr) || dbErr.Code() != want {
		t.Fatalf("expected SQLite constraint %d, got %v", want, err)
	}
}
