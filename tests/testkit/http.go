package testkit

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"
)

const AdminPassword = "dockery-test-admin-42"
const UserPassword = "dockery-test-user-42"

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func NewClient(t testing.TB, baseURL string) Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return Client{BaseURL: baseURL, HTTP: &http.Client{Jar: jar, Timeout: 90 * time.Second}}
}

type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

func (c Client) Send(t testing.TB, method, path string, body any, headers http.Header, want int) Response {
	t.Helper()
	var reader io.Reader
	switch v := body.(type) {
	case nil:
	case []byte:
		reader = bytes.NewReader(v)
	default:
		payload, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, c.BaseURL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != want {
		t.Fatalf("%s %s: got HTTP %d, want %d; body: %s", method, path, resp.StatusCode, want, raw)
	}
	return Response{Status: resp.StatusCode, Header: resp.Header, Body: raw}
}

func Decode[T any](t testing.TB, body []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return value
}

func Data[T any](t testing.TB, resp Response) T {
	t.Helper()
	envelope := Decode[struct {
		Code    *int            `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}](t, resp.Body)
	if envelope.Code == nil || *envelope.Code != 0 || envelope.Message != "ok" || len(envelope.Data) == 0 {
		t.Fatalf("expected successful Dockery response, got %s", resp.Body)
	}
	return Decode[T](t, envelope.Data)
}

type User struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	Disabled bool   `json:"disabled"`
}

func Login(t testing.TB, c Client, name, password string) User {
	t.Helper()
	// Match the SPA's session bootstrap before submitting credentials.
	c.Send(t, http.MethodGet, "/api/auth/me", nil, nil, http.StatusUnauthorized)
	resp := c.Send(t, http.MethodPost, "/api/auth/login", Credentials(name, password), nil, http.StatusOK)
	user := Data[User](t, resp)
	if user.ID == 0 || user.Username != name {
		t.Fatalf("unexpected authenticated user: %+v", user)
	}
	return user
}

func Credentials(name, password string) map[string]string {
	return map[string]string{"username": name, "password": password}
}

func CreateUser(t testing.TB, c Client, name, role string) User {
	t.Helper()
	body := Credentials(name, UserPassword)
	body["role"] = role
	return Data[User](t, c.Send(t, http.MethodPost, "/api/users", body, nil, http.StatusOK))
}

type CatalogItem struct {
	Repo     string `json:"repo"`
	Tag      string `json:"latest_tag"`
	TagCount int    `json:"tag_count"`
	Pulls    int    `json:"pull_count"`
}

func Catalog(t testing.TB, c Client) []CatalogItem {
	t.Helper()
	type catalog struct {
		Items []CatalogItem `json:"items"`
	}
	return Data[catalog](t, c.Send(t, http.MethodGet, "/api/registry/overview", nil, nil, http.StatusOK)).Items
}

func Await(t testing.TB, timeout time.Duration, description string, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if ready() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", description)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func Ready(baseURL, path string, status int) bool {
	client := &http.Client{Timeout: time.Second}
	resp, err := client.Get(baseURL + path)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == status
}

func LoopbackAddress(t testing.TB) string {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

func RequireContains(t testing.TB, value, fragment string) {
	t.Helper()
	if !strings.Contains(value, fragment) {
		t.Fatalf("expected %q to contain %q", value, fragment)
	}
}
