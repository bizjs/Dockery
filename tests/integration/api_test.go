package integration

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"dockery-tests/testkit"
)

const noUpstream = "http://127.0.0.1:1"

func TestHTTPContracts(t *testing.T) {
	_, c := startAPI(t, noUpstream)
	for _, path := range []string{"/healthz", "/readyz"} {
		resp := c.Send(t, "GET", path, nil, nil, 200)
		if data := testkit.Data[map[string]string](t, resp); data["status"] != "ok" {
			t.Fatalf("%s: got %v", path, data)
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("missing security headers: %v", resp.Header)
		}
	}
	preflight := http.Header{"Origin": {"http://example.com"}, "Access-Control-Request-Method": {"GET"}}
	if resp := c.Send(t, "OPTIONS", "/healthz", nil, preflight, 204); resp.Header.Get("Access-Control-Allow-Origin") == "" {
		t.Fatal("missing CORS response header")
	}
	resp := c.Send(t, "GET", "/ping?name=hello", nil, nil, 200)
	if data := testkit.Data[map[string]string](t, resp); data["pong"] != "hello" {
		t.Fatalf("query binding: got %v", data)
	}
	invalid := c.Send(t, "GET", "/ping", nil, nil, 422)
	assertBusinessError(t, invalid, 42200)
	type fieldError struct{ Field, Rule, Message string }
	if fields := testkit.Decode[struct{ Data []fieldError }](t, invalid.Body).Data; !slices.Equal(fields, []fieldError{{"name", "required", "is required"}}) {
		t.Fatalf("invalid input lost its field errors: %+v", fields)
	}
	id := http.Header{"X-Request-ID": {"dockery-contract"}}
	if got := c.Send(t, "GET", "/ping?name=hello", nil, id, 200).Header.Get("X-Request-ID"); got != "dockery-contract" {
		t.Fatalf("request ID was not propagated: %q", got)
	}
	if got := c.Send(t, "GET", "/ping?name=hello", nil, nil, 200).Header.Get("X-Request-ID"); got == "" {
		t.Fatal("request ID was not generated")
	}
	assertBusinessError(t, c.Send(t, "POST", "/api/auth/login", map[string]string{}, nil, 422), 0)
	c.Send(t, "GET", "/unregistered-route", nil, nil, 404)
	c.Send(t, "POST", "/healthz", nil, nil, 404)
}

func TestLoginRequestBodyLimit(t *testing.T) {
	_, client := startAPI(t, noUpstream)
	const limit = 1 << 20
	credentials, err := json.Marshal(testkit.Credentials("admin", testkit.AdminPassword))
	if err != nil {
		t.Fatal(err)
	}
	atLimit := append(credentials, bytes.Repeat([]byte{' '}, limit-len(credentials))...)
	tooLarge := append(atLimit, ' ')
	client.Send(t, http.MethodPost, "/api/auth/login", atLimit, nil, 200)

	t.Run("known content length", func(t *testing.T) {
		anonymous := testkit.NewClient(t, client.BaseURL)
		resp := anonymous.Send(t, http.MethodPost, "/api/auth/login", tooLarge, nil, http.StatusRequestEntityTooLarge)
		assertBusinessError(t, resp, 41300)
	})

	t.Run("chunked body", func(t *testing.T) {
		anonymous := testkit.NewClient(t, client.BaseURL)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, client.BaseURL+"/api/auth/login", bytes.NewReader(tooLarge))
		if err != nil {
			t.Fatal(err)
		}
		req.ContentLength = -1
		req.Header.Set("Content-Type", "application/json")
		resp, err := anonymous.HTTP.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("expected HTTP 413 for chunked body, got %d", resp.StatusCode)
		}
		assertBusinessError(t, testkit.Response{Body: body}, 41300)
	})
}

func TestProtectedRoutes(t *testing.T) {
	_, anonymous := startAPI(t, noUpstream)
	admin := testkit.NewClient(t, anonymous.BaseURL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	testkit.CreateUser(t, admin, "reader", "view")
	viewer := testkit.NewClient(t, admin.BaseURL)
	testkit.Login(t, viewer, "reader", testkit.UserPassword)
	routes := []struct {
		method, path string
		adminOnly    bool
	}{
		{"POST", "/api/auth/logout", false},
		{"GET", "/api/auth/me", false},
		{"PUT", "/api/users/1/password", false},
		{"GET", "/api/registry/catalog", false},
		{"GET", "/api/registry/overview", false},
		{"GET", "/api/registry/org/team/app/tags", false},
		{"GET", "/api/registry/org/team/app/tags/details", false},
		{"GET", "/api/registry/org/team/app/manifests/latest", false},
		{"GET", "/api/registry/org/manifests/app/manifests/latest", false},
		{"DELETE", "/api/registry/org/team/app/manifests/latest", false},
		{"GET", "/api/registry/org/team/app/blobs/sha256:abc", false},
		{"GET", "/api/users", true},
		{"POST", "/api/users", true},
		{"GET", "/api/users/1", true},
		{"PATCH", "/api/users/1", true},
		{"DELETE", "/api/users/1", true},
		{"GET", "/api/users/1/permissions", true},
		{"POST", "/api/users/1/permissions", true},
		{"PATCH", "/api/permissions/1", true},
		{"DELETE", "/api/permissions/1", true},
		{"POST", "/api/admin/gc", true},
		{"POST", "/api/admin/rotate-signing-key", true},
		{"GET", "/api/admin/registry-policy", true},
		{"PATCH", "/api/admin/registry-policy", true},
		{"GET", "/api/audit", true},
	}
	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			anonymous.Send(t, route.method, route.path, nil, nil, 401)
			if route.adminOnly {
				viewer.Send(t, route.method, route.path, nil, nil, 403)
			}
		})
	}
	anonymous.Send(t, "POST", "/api/registry/org/team/app/tags", nil, nil, 404)
	anonymous.Send(t, "GET", "/api/registry/org/team/app/tags/details/not-a-route", nil, nil, 404)
	anonymous.Send(t, "PUT", "/v2/org/team/app/blobs/uploads/unknown", nil, nil, 404)
	viewer.Send(t, "POST", "/api/auth/logout", nil, nil, 200)
	viewer.Send(t, "GET", "/api/auth/me", nil, nil, 401)
}

func TestUserLifecycleAndAudit(t *testing.T) {
	_, admin := startAPI(t, noUpstream)
	owner := testkit.Login(t, admin, "admin", testkit.AdminPassword)
	if me := testkit.Data[testkit.User](t, admin.Send(t, "GET", "/api/auth/me", nil, nil, 200)); me != owner {
		t.Fatalf("session profile: got %+v, want %+v", me, owner)
	}
	ownerPath := fmt.Sprintf("/api/users/%d", owner.ID)
	admin.Send(t, "PATCH", ownerPath, map[string]string{"role": "view"}, nil, 400)
	admin.Send(t, "PATCH", ownerPath, map[string]bool{"disabled": true}, nil, 400)
	admin.Send(t, "DELETE", ownerPath, nil, nil, 400)
	if got := testkit.Data[testkit.User](t, admin.Send(t, "GET", ownerPath, nil, nil, 200)); got != owner {
		t.Fatalf("a rejected update changed the last admin: %+v", got)
	}

	for _, invalid := range []map[string]string{
		{"username": "alice", "role": "unknown", "password": testkit.UserPassword},
		{"username": "alice", "role": "view", "password": "weak"},
	} {
		admin.Send(t, "POST", "/api/users", invalid, nil, 422)
	}
	alice := testkit.CreateUser(t, admin, "alice", "view")
	alicePath := fmt.Sprintf("/api/users/%d", alice.ID)
	if got := testkit.Data[testkit.User](t, admin.Send(t, "GET", alicePath, nil, nil, 200)); got != alice {
		t.Fatalf("get created user: got %+v, want %+v", got, alice)
	}
	type userList struct{ Items []testkit.User }
	if got := testkit.Data[userList](t, admin.Send(t, "GET", "/api/users", nil, nil, 200)); len(got.Items) != 2 {
		t.Fatalf("expected two users, got %+v", got)
	}
	admin.Send(t, "PATCH", alicePath, map[string]string{"role": "write"}, nil, 200)
	viewer := testkit.NewClient(t, admin.BaseURL)
	unknown := viewer.Send(t, "POST", "/api/auth/login", testkit.Credentials("unknown", testkit.UserPassword), nil, 401)
	badPassword := viewer.Send(t, "POST", "/api/auth/login", testkit.Credentials("alice", "wrong-password"), nil, 401)
	assertBusinessError(t, unknown, 40101)
	if string(unknown.Body) != string(badPassword.Body) {
		t.Fatal("unknown users and wrong passwords expose different error responses")
	}
	if got := testkit.Login(t, viewer, "alice", testkit.UserPassword); got.Role != "write" {
		t.Fatalf("role change was not applied: %+v", got)
	}
	const newPassword = "alice-test-new-password"
	viewer.Send(t, "PUT", ownerPath+"/password", map[string]string{"new_password": newPassword}, nil, 403)
	viewer.Send(t, "PUT", alicePath+"/password", map[string]string{"old_password": "wrong", "new_password": newPassword}, nil, 401)
	viewer.Send(t, "PUT", alicePath+"/password", map[string]string{"old_password": testkit.UserPassword, "new_password": newPassword}, nil, 200)
	viewer.Send(t, "POST", "/api/auth/logout", nil, nil, 200)
	viewer.Send(t, "POST", "/api/auth/login", testkit.Credentials("alice", testkit.UserPassword), nil, 401)
	testkit.Login(t, viewer, "alice", newPassword)
	viewer.Send(t, "POST", "/api/auth/logout", nil, nil, 200)
	admin.Send(t, "PATCH", alicePath, map[string]bool{"disabled": true}, nil, 200)
	viewer.Send(t, "POST", "/api/auth/login", testkit.Credentials("alice", newPassword), nil, 401)
	admin.Send(t, "PATCH", alicePath, map[string]bool{"disabled": false}, nil, 200)
	admin.Send(t, "PUT", alicePath+"/password", map[string]string{"new_password": testkit.UserPassword}, nil, 200)
	testkit.Login(t, viewer, "alice", testkit.UserPassword)
	admin.Send(t, "DELETE", alicePath, nil, nil, 200)
	admin.Send(t, "GET", alicePath, nil, nil, 404)
	viewer.Send(t, "POST", "/api/auth/login", testkit.Credentials("alice", testkit.UserPassword), nil, 401)
	assertAudit(t, admin, "user.deleted", "user:alice")

	testkit.CreateUser(t, admin, "backup-admin", "admin")
	if got := testkit.Data[testkit.User](t, admin.Send(t, "PATCH", ownerPath, map[string]string{"role": "view"}, nil, 200)); got.Role != "view" {
		t.Fatalf("demotion with a second admin returned %+v", got)
	}
}

func assertBusinessError(t *testing.T, resp testkit.Response, code int) {
	t.Helper()
	got := testkit.Decode[struct{ Code int }](t, resp.Body).Code
	if got == 0 || (code > 0 && got != code) {
		t.Fatalf("unexpected business error code: got %d, want %d (0 means any nonzero code)", got, code)
	}
}

type permission struct {
	ID      int    `json:"id"`
	Pattern string `json:"repo_pattern"`
}

type permissionList struct{ Items []permission }

func TestRepositoryPermissionsAndDockerToken(t *testing.T) {
	_, admin := startAPI(t, noUpstream)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	user := testkit.CreateUser(t, admin, "writer", "write")
	path := fmt.Sprintf("/api/users/%d/permissions", user.ID)
	requested := "repository:team/app:pull,push,delete"
	assertTokenActions(t, admin, "writer", requested, "pull", "push", "delete")
	grant := map[string][]string{"repo_patterns": {"team/*"}}
	items := testkit.Data[permissionList](t, admin.Send(t, "POST", path, grant, nil, 200)).Items
	if len(items) != 1 || items[0].Pattern != "team/*" {
		t.Fatalf("grant returned %+v", items)
	}
	if dup := testkit.Data[permissionList](t, admin.Send(t, "POST", path, grant, nil, 200)); len(dup.Items) != 0 {
		t.Fatalf("duplicate grant returned %+v", dup)
	}
	if list := testkit.Data[permissionList](t, admin.Send(t, "GET", path, nil, nil, 200)); len(list.Items) != 1 || list.Items[0] != items[0] {
		t.Fatalf("permission list returned %+v", list)
	}
	assertTokenActions(t, admin, "writer", requested, "pull", "push", "delete")
	assertTokenActions(t, admin, "writer", "repository:team/app:pull,push", "pull", "push")
	assertTokenActions(t, admin, "writer", "repository:team/app:delete", "delete")
	assertTokenActions(t, admin, "writer", "repository:other/app:pull")
	assertTokenActions(t, admin, "writer", "repository:team/nested/app:pull,push")
	idPath := fmt.Sprintf("/api/permissions/%d", items[0].ID)
	admin.Send(t, "PATCH", idPath, map[string]string{"repo_pattern": "other/**"}, nil, 200)
	assertTokenActions(t, admin, "writer", requested)
	admin.Send(t, "DELETE", idPath, nil, nil, 200)
	assertTokenActions(t, admin, "writer", requested, "pull", "push", "delete")
	reader := testkit.CreateUser(t, admin, "reader", "view")
	assertTokenActions(t, admin, "reader", requested, "pull")
	assertTokenActions(t, admin, "reader", "repository:other/app:pull", "pull")
	assertTokenActions(t, admin, "reader", "repository:other/app:push")
	readerPath := fmt.Sprintf("/api/users/%d/permissions", reader.ID)
	admin.Send(t, "POST", readerPath, grant, nil, 200)
	assertTokenActions(t, admin, "reader", "repository:team/app:pull", "pull")
	assertTokenActions(t, admin, "reader", "repository:team/app:pull,push", "pull")
	assertTokenActions(t, admin, "reader", "repository:team/app:push")
	assertTokenActions(t, admin, "reader", "repository:other/app:pull")
	assertTokenActions(t, admin, "", requested)
	bad := admin.Send(t, "GET", "/token", nil, basic("writer", "wrong-password"), 401)
	assertDockerError(t, bad, "UNAUTHORIZED")
}

func basic(user, password string) http.Header {
	return http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))}}
}

func token(t *testing.T, c testkit.Client, scope string, headers http.Header) string {
	t.Helper()
	resp := c.Send(t, "GET", "/token?scope="+url.QueryEscape(scope), nil, headers, 200)
	got := testkit.Decode[struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Code        *int   `json:"code"`
	}](t, resp.Body)
	if got.Token == "" || got.Token != got.AccessToken || got.ExpiresIn != 300 || got.Code != nil {
		t.Fatalf("expected raw Docker token response, got %s", resp.Body)
	}
	return got.Token
}

func assertTokenActions(t *testing.T, c testkit.Client, username, scope string, want ...string) {
	t.Helper()
	var headers http.Header
	if username != "" {
		headers = basic(username, testkit.UserPassword)
	}
	parts := strings.Split(token(t, c, scope, headers), ".")
	if len(parts) != 3 {
		t.Fatal("expected a signed JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	claims := testkit.Decode[struct {
		Access []struct {
			Type, Name string
			Actions    []string
		}
	}](t, payload)
	if len(want) == 0 && len(claims.Access) == 0 {
		return
	}
	if len(claims.Access) != 1 {
		t.Fatalf("%s requesting %s: got %+v, want %v", username, scope, claims.Access, want)
	}
	access := claims.Access[0]
	if access.Type+":"+access.Name != scope[:strings.LastIndexByte(scope, ':')] ||
		!slices.Equal(slices.Sorted(slices.Values(access.Actions)), slices.Sorted(slices.Values(want))) {
		t.Fatalf("%s requesting %s: got %+v, want %v", username, scope, access, want)
	}
}

func assertDockerError(t *testing.T, resp testkit.Response, code string) {
	t.Helper()
	got := testkit.Decode[struct {
		Errors []struct{ Code string }
		Code   *int
	}](t, resp.Body)
	if got.Code != nil || len(got.Errors) != 1 || got.Errors[0].Code != code {
		t.Fatalf("expected raw Docker error %s, got %s", code, resp.Body)
	}
}

func assertAudit(t *testing.T, c testkit.Client, action, target string) {
	t.Helper()
	entries := testkit.Data[struct {
		Items []struct {
			Action, Target string
			Success        bool
		}
	}](t, c.Send(t, "GET", "/api/audit?actor=admin&action="+url.QueryEscape(action), nil, nil, 200))
	for _, entry := range entries.Items {
		if entry.Action == action && entry.Target == target && entry.Success {
			return
		}
	}
	t.Fatalf("audit action %q for %q was not found: %+v", action, target, entries)
}
