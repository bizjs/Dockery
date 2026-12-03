package integration

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"dockery-tests/testkit"
)

const policyExclusionsKey = "registry.tag_overwrite_exclusions"

type policyResponse struct {
	Protect    bool     `json:"prevent_tag_overwrite"`
	Exclusions []string `json:"overwrite_exclusions"`
	Version    int      `json:"version"`
	Actor      string   `json:"updated_by"`
}

func seedPolicyValue(t *testing.T, db *sql.DB, key, value string, version int) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `INSERT INTO system_settings (key, value, version, updated_at, updated_by)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP, 'old-version')
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, version=excluded.version`, key, value, version)
	if err != nil {
		t.Fatal(err)
	}
}

func TestRegistryPolicyLoadsLegacyValuesAndPersistsIdempotentUpdates(t *testing.T) {
	f := newFixture(t, noUpstream)
	stop := f.start(t, testkit.AdminPassword)
	db := f.openDB(t)
	stop()
	seedPolicyValue(t, db, preventOverwriteKey, "true", 4)
	f.start(t, "")
	admin := testkit.NewClient(t, "http://"+f.address)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	before := testkit.Data[policyResponse](t, admin.Send(t, http.MethodGet, guardPolicyPath, nil, nil, 200))
	if !before.Protect || len(before.Exclusions) != 0 || before.Version != 4 || before.Actor != "old-version" {
		t.Fatalf("legacy policy was not loaded: %+v", before)
	}
	update := map[string]any{"prevent_tag_overwrite": true, "overwrite_exclusions": []string{"nightly", " latest ", "latest"}, "version": 4}
	updated := testkit.Data[policyResponse](t, admin.Send(t, http.MethodPatch, guardPolicyPath, update, nil, 200))
	if !updated.Protect || updated.Version != 5 || updated.Actor != "admin" || !slices.Equal(updated.Exclusions, []string{"latest", "nightly"}) {
		t.Fatalf("policy did not normalize and persist exclusions: %+v", updated)
	}
	if primary := readPersistedPolicy(t, db); primary != (persistedSetting{"true", 5, "admin"}) {
		t.Fatalf("primary policy format changed: %+v", primary)
	}
	var stored persistedSetting
	if err := db.QueryRowContext(t.Context(), "SELECT value, version, updated_by FROM system_settings WHERE key = ?", policyExclusionsKey).
		Scan(&stored.Value, &stored.Version, &stored.Actor); err != nil || stored != (persistedSetting{`["latest","nightly"]`, 5, "admin"}) {
		t.Fatalf("unexpected persisted exclusions: %+v (%v)", stored, err)
	}
	testkit.CreateUser(t, admin, "other-admin", "admin")
	other := testkit.NewClient(t, admin.BaseURL)
	testkit.Login(t, other, "other-admin", testkit.UserPassword)
	other.Send(t, http.MethodPatch, guardPolicyPath, update, nil, 409)
	update["version"] = 5
	idempotent := testkit.Data[policyResponse](t, other.Send(t, http.MethodPatch, guardPolicyPath, update, nil, 200))
	if idempotent.Version != 5 || idempotent.Actor != "admin" {
		t.Fatalf("idempotent settings update changed persistence metadata: %+v", idempotent)
	}
}

func TestStartupRejectsInvalidStoredRegistryPolicy(t *testing.T) {
	f := newFixture(t, noUpstream)
	stop := f.start(t, testkit.AdminPassword)
	db := f.openDB(t)
	stop()
	for _, tc := range []struct{ key, value string }{
		{preventOverwriteKey, "null"}, {preventOverwriteKey, `"false"`}, {preventOverwriteKey, "0"}, {preventOverwriteKey, "{}"},
		{policyExclusionsKey, "null"}, {policyExclusionsKey, `"latest"`}, {policyExclusionsKey, `["release/*"]`},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			if _, err := db.ExecContext(t.Context(), "DELETE FROM system_settings"); err != nil {
				t.Fatal(err)
			}
			seedPolicyValue(t, db, preventOverwriteKey, "true", 1)
			seedPolicyValue(t, db, tc.key, tc.value, 1)
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			output, err := f.command(ctx, "").CombinedOutput()
			if err == nil || ctx.Err() != nil {
				t.Fatalf("invalid persisted policy must fail startup: %s (%v)", output, err)
			}
			testkit.RequireContains(t, string(output), "initialize registry policy")
		})
	}
}

func TestRegistryPolicyChangeWaitsForAnActiveManifestWrite(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	registry := &manifestRegistry{
		tags: make(map[string]string),
		beforePut: func(req *http.Request, ordinal int) int {
			if ordinal == 1 {
				close(entered)
				select {
				case <-release:
				case <-req.Context().Done():
				}
			}
			return 0
		},
	}
	upstream := httptest.NewServer(registry)
	t.Cleanup(upstream.Close)
	_, admin := startAPI(t, upstream.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	_, first := startManifestPut(t, admin, "", "release", []byte(firstManifest))
	awaitSignal(t, entered, "manifest write reaches upstream before the policy update")
	sent, update := startRequest(t, admin, http.MethodPatch, guardPolicyPath,
		[]byte(`{"prevent_tag_overwrite":true,"version":0}`), http.Header{"Content-Type": {"application/json"}})
	awaitSignal(t, sent, "policy update sent during the upstream write")
	select {
	case resp := <-update:
		t.Fatalf("policy updated before the active write completed: %+v", resp)
	case <-time.After(100 * time.Millisecond):
	}
	_, queued := startManifestPut(t, admin, "", "release", []byte(secondManifest))
	unblock()
	assertAsyncResult(t, first, 201)
	if result := testkit.Data[policyResponse](t, assertAsyncResult(t, update, 200)); !result.Protect || result.Version != 1 {
		t.Fatalf("unexpected policy after release: %+v", result)
	}
	assertDockerError(t, assertAsyncResult(t, queued, 401), "UNAUTHORIZED")
	if _, writes, _ := registry.state(); writes != 1 {
		t.Fatalf("queued unprotected write reached registry: %d writes", writes)
	}
}
