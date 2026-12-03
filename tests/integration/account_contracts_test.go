package integration

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"dockery-tests/testkit"
)

func TestFreshLoginIssuesSessionCookieAndRestartInvalidatesIt(t *testing.T) {
	f := newFixture(t, noUpstream)
	stop := f.start(t, testkit.AdminPassword)
	client := testkit.NewClient(t, "http://"+f.address)
	login := client.Send(t, http.MethodPost, "/api/auth/login", testkit.Credentials("admin", testkit.AdminPassword), nil, 200)
	if cookies := (&http.Response{Header: login.Header}).Cookies(); !slices.ContainsFunc(cookies, func(cookie *http.Cookie) bool {
		return cookie.Name == "dockery_session" && cookie.Value != "" && cookie.HttpOnly && cookie.Path == "/" &&
			cookie.SameSite == http.SameSiteLaxMode && cookie.MaxAge == 3600
	}) {
		t.Fatalf("direct login must issue the configured session cookie: %v", login.Header.Values("Set-Cookie"))
	}
	if me := testkit.Data[testkit.User](t, client.Send(t, http.MethodGet, "/api/auth/me", nil, nil, 200)); me.Username != "admin" || me.Role != "admin" {
		t.Fatalf("direct login did not establish the administrator session: %+v", me)
	}
	stop()
	f.start(t, "")
	assertBusinessError(t, client.Send(t, http.MethodGet, "/api/auth/me", nil, nil, 401), 40100)
	testkit.Login(t, client, "admin", testkit.AdminPassword)
	origin, err := url.Parse(client.BaseURL)
	if err != nil {
		t.Fatal(err)
	}
	oldCookie := client.HTTP.Jar.Cookies(origin)
	logout := client.Send(t, http.MethodPost, "/api/auth/logout", nil, nil, 200)
	if cookies := (&http.Response{Header: logout.Header}).Cookies(); !slices.ContainsFunc(cookies, func(cookie *http.Cookie) bool {
		return cookie.Name == "dockery_session" && cookie.Path == "/" && cookie.Value == "" && cookie.MaxAge < 0
	}) {
		t.Fatalf("logout must clear the session cookie: %v", logout.Header.Values("Set-Cookie"))
	}
	old := testkit.NewClient(t, client.BaseURL)
	old.HTTP.Jar.SetCookies(origin, oldCookie)
	assertBusinessError(t, old.Send(t, http.MethodGet, "/api/auth/me", nil, nil, 401), 40100)
}

func TestSecureSessionCookieFollowsConfiguration(t *testing.T) {
	f := newFixture(t, noUpstream)
	updateFixtureConfig(t, f, "    cookie_name: dockery_session", "    cookie_name: dockery_secure\n    cookie_secure: true")
	f.start(t, testkit.AdminPassword)
	client := testkit.NewClient(t, "http://"+f.address)
	login := client.Send(t, http.MethodPost, "/api/auth/login", testkit.Credentials("admin", testkit.AdminPassword), nil, 200)
	cookies := (&http.Response{Header: login.Header}).Cookies()
	if len(cookies) != 1 || cookies[0].Name != "dockery_secure" || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatalf("expected the configured secure cookie: %v", login.Header.Values("Set-Cookie"))
	}
	client = testkit.NewClient(t, client.BaseURL)
	client.Send(t, http.MethodGet, "/api/auth/me", nil, nil, 401)
	client.Send(t, http.MethodGet, "/api/auth/me", nil, http.Header{"Cookie": {"dockery_session=" + cookies[0].Value}}, 401)
	client.Send(t, http.MethodGet, "/api/auth/me", nil, http.Header{"Cookie": {"dockery_secure=" + cookies[0].Value}}, 200)
}

func TestAccountChangesAreEnforcedOnExistingSessions(t *testing.T) {
	_, admin := startAPI(t, noUpstream)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	other := testkit.CreateUser(t, admin, "other-admin", "admin")
	otherPath := fmt.Sprintf("/api/users/%d", other.ID)
	client := testkit.NewClient(t, admin.BaseURL)
	testkit.Login(t, client, other.Username, testkit.UserPassword)
	client.Send(t, http.MethodGet, "/api/users", nil, nil, 200)
	admin.Send(t, http.MethodPatch, otherPath, map[string]string{"role": "view"}, nil, 200)
	assertBusinessError(t, client.Send(t, http.MethodGet, "/api/users", nil, nil, 403), 40300)
	if me := testkit.Data[testkit.User](t, client.Send(t, http.MethodGet, "/api/auth/me", nil, nil, 200)); me.Role != "view" {
		t.Fatalf("profile did not reflect the authorization change: %+v", me)
	}
	admin.Send(t, http.MethodPatch, otherPath, map[string]bool{"disabled": true}, nil, 200)
	assertBusinessError(t, client.Send(t, http.MethodGet, "/api/auth/me", nil, nil, 401), 40100)
	client.Send(t, http.MethodGet, "/api/registry/overview", nil, nil, 401)
	admin.Send(t, http.MethodPatch, otherPath, map[string]bool{"disabled": false}, nil, 200)
	client = testkit.NewClient(t, admin.BaseURL)
	testkit.Login(t, client, other.Username, testkit.UserPassword)
	admin.Send(t, http.MethodDelete, otherPath, nil, nil, 200)
	assertBusinessError(t, client.Send(t, http.MethodGet, "/api/auth/me", nil, nil, 401), 40100)
}

func TestUserAndPermissionConflictsAndDeletion(t *testing.T) {
	f, admin := startAPI(t, noUpstream)
	owner := testkit.Login(t, admin, "admin", testkit.AdminPassword)
	assertBusinessError(t, admin.Send(t, http.MethodPost, "/api/users", []byte(`{"username":`), nil, 400), 0)
	for _, path := range []string{"/api/users/0", "/api/users/no-user", "/api/users/-1", "/api/users/99999999999999999999"} {
		assertBusinessError(t, admin.Send(t, http.MethodGet, path, nil, nil, 400), 0)
	}
	const missing = "/api/users/1999"
	admin.Send(t, http.MethodGet, missing, nil, nil, 404)
	admin.Send(t, http.MethodPatch, missing, map[string]string{"role": "write"}, nil, 404)
	admin.Send(t, http.MethodPut, missing+"/password", map[string]string{"new_password": testkit.UserPassword}, nil, 404)
	admin.Send(t, http.MethodDelete, missing, nil, nil, 404)
	admin.Send(t, http.MethodGet, missing+"/permissions", nil, nil, 404)
	patterns := map[string][]string{"repo_patterns": {"team/*", "shared/*"}}
	admin.Send(t, http.MethodPost, missing+"/permissions", patterns, nil, 404)
	admin.Send(t, http.MethodPost, fmt.Sprintf("/api/users/%d/permissions", owner.ID), patterns, nil, 400)

	user := testkit.CreateUser(t, admin, "duplicate-check", "write")
	userPath := fmt.Sprintf("/api/users/%d", user.ID)
	admin.Send(t, http.MethodPost, "/api/users", map[string]string{"username": user.Username, "role": "view", "password": testkit.UserPassword}, nil, 409)
	admin.Send(t, http.MethodPost, userPath+"/permissions", map[string][]string{"repo_patterns": {}}, nil, 422)
	granted := testkit.Data[permissionList](t, admin.Send(t, http.MethodPost, userPath+"/permissions", patterns, nil, 200)).Items
	if len(granted) != 2 || granted[0].Pattern != "team/*" || granted[1].Pattern != "shared/*" {
		t.Fatalf("unexpected batch grant: %+v", granted)
	}
	admin.Send(t, http.MethodPatch, fmt.Sprintf("/api/permissions/%d", granted[0].ID), map[string]string{"repo_pattern": "shared/*"}, nil, 409)
	admin.Send(t, http.MethodPatch, "/api/permissions/0", map[string]string{"repo_pattern": "team/*"}, nil, 400)
	admin.Send(t, http.MethodPatch, "/api/permissions/1999", map[string]string{"repo_pattern": "team/*"}, nil, 404)
	admin.Send(t, http.MethodDelete, "/api/permissions/1999", nil, nil, 404)
	if list := testkit.Data[permissionList](t, admin.Send(t, http.MethodGet, userPath+"/permissions", nil, nil, 200)); !slices.Equal(list.Items, granted) {
		t.Fatalf("conflicting grant update mutated persisted permissions: %+v", list)
	}
	db := f.openDB(t)
	if _, err := db.ExecContext(t.Context(), `CREATE TRIGGER fixture_reject_disable BEFORE UPDATE OF disabled ON users
		WHEN NEW.disabled = 1 BEGIN SELECT RAISE(ABORT, 'test update failure'); END;`); err != nil {
		t.Fatal(err)
	}
	admin.Send(t, http.MethodPatch, userPath, map[string]any{"role": "view", "disabled": true}, nil, 500)
	if account := testkit.Data[testkit.User](t, admin.Send(t, http.MethodGet, userPath, nil, nil, 200)); account.Role != "write" || account.Disabled {
		t.Fatalf("failed combined account update committed a partial change: %+v", account)
	}
	audit := testkit.Data[queriedAudit](t, admin.Send(t, http.MethodGet, "/api/audit?action=user.role_changed", nil, nil, 200))
	if audit.Total != 0 {
		t.Fatalf("failed account update wrote a successful role audit: %+v", audit)
	}
	if _, err := db.ExecContext(t.Context(), "DROP TRIGGER fixture_reject_disable"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `CREATE TRIGGER fixture_reject_delete BEFORE DELETE ON users
		BEGIN SELECT RAISE(ABORT, 'test write failure'); END;`); err != nil {
		t.Fatal(err)
	}
	admin.Send(t, http.MethodDelete, userPath, nil, nil, 500)
	if list := testkit.Data[permissionList](t, admin.Send(t, http.MethodGet, userPath+"/permissions", nil, nil, 200)); !slices.Equal(list.Items, granted) {
		t.Fatalf("failed account deletion did not roll back the grant removal: %+v", list)
	}
	if _, err := db.ExecContext(t.Context(), "DROP TRIGGER fixture_reject_delete"); err != nil {
		t.Fatal(err)
	}
	admin.Send(t, http.MethodDelete, userPath, nil, nil, 200)
	admin.Send(t, http.MethodGet, userPath+"/permissions", nil, nil, 404)
	for _, p := range granted {
		admin.Send(t, http.MethodDelete, fmt.Sprintf("/api/permissions/%d", p.ID), nil, nil, 404)
	}
}

func TestLastEnabledAdministratorIsProtectedDuringConcurrentDemotions(t *testing.T) {
	_, admin := startAPI(t, noUpstream)
	owner := testkit.Login(t, admin, "admin", testkit.AdminPassword)
	backup := testkit.CreateUser(t, admin, "backup", "admin")
	ownerPath := fmt.Sprintf("/api/users/%d", owner.ID)
	backupPath := fmt.Sprintf("/api/users/%d", backup.ID)
	admin.Send(t, http.MethodPatch, backupPath, map[string]bool{"disabled": true}, nil, 200)
	admin.Send(t, http.MethodPatch, ownerPath, map[string]string{"role": "view"}, nil, 400)
	admin.Send(t, http.MethodPatch, backupPath, map[string]bool{"disabled": false}, nil, 200)
	admin.Send(t, http.MethodPatch, ownerPath, map[string]any{"role": "view", "disabled": true}, nil, 400)
	if current := testkit.Data[testkit.User](t, admin.Send(t, http.MethodGet, ownerPath, nil, nil, 200)); current.Role != "admin" || current.Disabled {
		t.Fatalf("failed account update partially applied: %+v", current)
	}
	second := testkit.NewClient(t, admin.BaseURL)
	testkit.Login(t, second, backup.Username, testkit.UserPassword)
	change := []byte(`{"role":"view"}`)
	headers := http.Header{"Content-Type": {"application/json"}}
	_, firstDone := startRequest(t, admin, http.MethodPatch, ownerPath, change, headers)
	_, secondDone := startRequest(t, second, http.MethodPatch, backupPath, change, headers)
	first := awaitSignal(t, firstDone, "first demotion response")
	last := awaitSignal(t, secondDone, "second demotion response")
	if first.err != nil || last.err != nil {
		t.Fatalf("demotion requests failed: %v, %v", first.err, last.err)
	}
	statuses := []int{first.response.Status, last.response.Status}
	slices.Sort(statuses)
	if !slices.Equal(statuses, []int{200, 400}) {
		t.Fatalf("the last active administrator must remain: statuses %v", statuses)
	}
	remaining := admin
	if first.response.Status == 200 {
		remaining = second
	}
	users := testkit.Data[struct{ Items []testkit.User }](t, remaining.Send(t, http.MethodGet, "/api/users", nil, nil, 200))
	active := 0
	for _, user := range users.Items {
		if user.Role == "admin" && !user.Disabled {
			active++
		}
	}
	if active != 1 {
		t.Fatalf("expected exactly one active administrator: %+v", users)
	}
}

func TestRegistryAndWebCredentialsEnforceBcryptByteLimit(t *testing.T) {
	_, admin := startAPI(t, noUpstream)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	limit := strings.Repeat("密", 24)
	tooLong := limit + "x"
	request := func(password string) map[string]string {
		return map[string]string{"username": "byte-limit", "password": password, "role": "view"}
	}
	admin.Send(t, http.MethodPost, "/api/users", request(tooLong), nil, 400)
	user := testkit.Data[testkit.User](t, admin.Send(t, http.MethodPost, "/api/users", request(limit), nil, 200))
	path := fmt.Sprintf("/api/users/%d/password", user.ID)
	admin.Send(t, http.MethodPut, path, map[string]string{"new_password": tooLong}, nil, 400)
	viewer := testkit.NewClient(t, admin.BaseURL)
	assertBusinessError(t, viewer.Send(t, http.MethodPost, "/api/auth/login", testkit.Credentials(user.Username, tooLong), nil, 401), 40101)
	assertDockerError(t, viewer.Send(t, http.MethodGet, "/token", nil, basic(user.Username, tooLong), 401), "UNAUTHORIZED")
	testkit.Login(t, viewer, user.Username, limit)
	token(t, viewer, "repository:team/app:pull", basic(user.Username, limit))
}

type queriedAudit struct {
	Items []struct {
		ID      int
		Ts      int64
		Actor   string
		Action  string
		Target  string
		Success bool
		Detail  map[string]any
	}
	Total int
}

func TestAuditFiltersAndStablePagination(t *testing.T) {
	f, admin := startAPI(t, noUpstream)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	db := f.openDB(t)
	const base int64 = 1_750_000_000
	for _, entry := range []struct {
		second                int64
		actor, action, target string
		success               bool
	}{
		{base - 1, "Audit-Operator", "token.denied", "excluded-earlier", false},
		{base, "Audit-Operator", "token.denied", "oldest", false},
		{base + 1, "Audit-Operator", "token.denied", "second", false},
		{base + 1, "Audit-Operator", "token.denied", "newest", false},
		{base + 1, "Other", "token.denied", "excluded-actor", false},
		{base + 1, "Audit-Operator", "token.issued", "excluded-action", true},
		{base + 2, "Audit-Operator", "token.denied", "excluded-later", false},
	} {
		detail := fmt.Sprintf(`{"target":%q}`, entry.target)
		if _, err := db.ExecContext(t.Context(), `INSERT INTO audit_logs (ts, actor, action, target, success, detail)
			VALUES (?, ?, ?, ?, ?, ?)`, time.Unix(entry.second, 500*time.Millisecond.Nanoseconds()), entry.actor, entry.action, entry.target, entry.success, detail); err != nil {
			t.Fatal(err)
		}
	}
	filter := fmt.Sprintf("/api/audit?actor=operator&action=token.denied&since=%d&until=%d&limit=1", base, base+1)
	var previousID int
	for offset, target := range []string{"newest", "second", "oldest"} {
		page := testkit.Data[queriedAudit](t, admin.Send(t, http.MethodGet, filter+fmt.Sprintf("&offset=%d", offset), nil, nil, 200))
		if page.Total != 3 || len(page.Items) != 1 {
			t.Fatalf("filtered page %d: %+v", offset, page)
		}
		item := page.Items[0]
		if item.Target != target || item.Actor != "Audit-Operator" || item.Action != "token.denied" || item.Detail["target"] != target || item.Success ||
			item.Ts < base || item.Ts > base+1 || (previousID != 0 && item.ID >= previousID) {
			t.Fatalf("audit item %d: got %+v, want %q with metadata", offset, item, target)
		}
		previousID = item.ID
	}
	for _, path := range []string{filter + "&offset=3", "/api/audit?actor=missing-operator"} {
		page := testkit.Data[queriedAudit](t, admin.Send(t, http.MethodGet, path, nil, nil, 200))
		if page.Items == nil || len(page.Items) != 0 {
			t.Fatalf("audit empty page must use an array: %+v", page)
		}
	}
	assertBusinessError(t, admin.Send(t, http.MethodGet, "/api/audit?limit=invalid", nil, nil, 400), 0)
	for _, query := range []string{"limit=501", "limit=-1", "offset=-1", "actor=" + strings.Repeat("x", 65)} {
		assertBusinessError(t, admin.Send(t, http.MethodGet, "/api/audit?"+query, nil, nil, 422), 0)
	}
}
