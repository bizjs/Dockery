package integration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"dockery-tests/testkit"
)

var apiBinary string
var coverageDir string

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "dockery-integration-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	apiBinary = filepath.Join(dir, "dockery-api")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	args := []string{"build", "-o", apiBinary}
	if requested := os.Getenv("DOCKERY_TEST_COVERAGE_DIR"); requested != "" {
		coverageDir, err = filepath.Abs(requested)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.MkdirAll(coverageDir, 0755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		args = append(args, "-cover", "-coverpkg=./...")
	}
	build := exec.CommandContext(ctx, "go", append(args, "./cmd/api")...)
	build.Dir = "../../apps/api"
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "build Dockery API:", err)
		return 1
	}
	return m.Run()
}

type fixture struct {
	dir     string
	address string
	env     []string
	config  string
}

func newFixture(t *testing.T, upstream string) fixture {
	t.Helper()
	f := fixture{dir: t.TempDir(), address: testkit.LoopbackAddress(t), config: "config.yaml"}
	writeFile(t, filepath.Join(f.dir, "supervisorctl"), "#!/bin/sh\ncase \"$3\" in stop|start) exit 0;; *) exit 1;; esac\n", 0700)
	writeFile(t, filepath.Join(f.dir, "registry"), "#!/bin/sh\n[ \"$1\" = garbage-collect ] && echo 'test registry collected'\n", 0700)
	config := fmt.Sprintf(`server:
  http:
    addr: %q
    timeout: 20s
data:
  database:
    driver: sqlite
    source: file:dockery.db?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)
dockery:
  admin:
    username: admin
  keystore:
    private_path: jwt-private.pem
    jwks_path: jwt-jwks.json
  token:
    issuer: dockery-api
    audience: dockery
    ttl_seconds: 300
    public_url: http://127.0.0.1:5001
  session:
    cookie_name: dockery_session
    ttl_hours: 1
  webhook:
    secret_path: webhook-secret
  registry:
    upstream_url: %q
  gc:
    supervisorctl_bin: ./supervisorctl
    registry_bin: ./registry
    registry_root_dir: ./registry-data
    timeout_seconds: 10
`, f.address, upstream)
	writeFile(t, filepath.Join(f.dir, "config.yaml"), config, 0600)
	return f
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) command(ctx context.Context, password string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, apiBinary, append([]string{"-conf", f.config}, args...)...)
	cmd.Dir = f.dir
	cmd.Env = append(os.Environ(), "DOCKERY_ADMIN_USERNAME=admin", "DOCKERY_ADMIN_PASSWORD="+password,
		"REGISTRY_AUTH_TOKEN_REALM=", "DOCKERY_PUBLIC_URL=http://"+f.address)
	cmd.Env = append(cmd.Env, f.env...)
	if coverageDir != "" {
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+coverageDir)
	}
	return cmd
}

func (f fixture) openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(f.dir, "dockery.db")+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func (f fixture) start(t *testing.T, password string) func() {
	t.Helper()
	logFile, err := os.CreateTemp(f.dir, "api-*.log")
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	// Use cleanup instead of t.Context so we can stop and restart the same database.
	ctx, cancel := context.WithCancel(context.Background())
	cmd := f.command(ctx, password)
	if coverageDir != "" {
		// A graceful exit lets Go write the API subprocess's counters.
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
		cmd.WaitDelay = 5 * time.Second
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	stop := func() { cancel(); <-done }
	t.Cleanup(func() {
		stop()
		if t.Failed() {
			log, _ := os.ReadFile(logFile.Name())
			t.Logf("Dockery API log:\n%s", log)
		}
	})
	testkit.Await(t, 10*time.Second, "Dockery API readiness", func() bool {
		select {
		case <-done:
			t.Fatal("Dockery API exited during startup")
		default:
		}
		return testkit.Ready("http://"+f.address, "/readyz", http.StatusOK)
	})
	return stop
}

func startAPI(t *testing.T, upstream string) (fixture, testkit.Client) {
	t.Helper()
	f := newFixture(t, upstream)
	f.start(t, testkit.AdminPassword)
	return f, testkit.NewClient(t, "http://"+f.address)
}

func TestConfigDirectoryLoadsOverrides(t *testing.T) {
	f := newFixture(t, noUpstream)
	configDir := filepath.Join(f.dir, "configs")
	if err := os.Mkdir(configDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(f.dir, f.config), filepath.Join(configDir, "00-base.yaml")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(configDir, "10-session.yaml"), "dockery:\n  session:\n    cookie_name: 001234\n", 0600)
	f.config = "configs"
	f.start(t, testkit.AdminPassword)
	client := testkit.NewClient(t, "http://"+f.address)
	login := client.Send(t, http.MethodPost, "/api/auth/login", testkit.Credentials("admin", testkit.AdminPassword), nil, 200)
	cookies := (&http.Response{Header: login.Header}).Cookies()
	if len(cookies) != 1 || cookies[0].Name != "001234" || cookies[0].MaxAge != 3600 {
		t.Fatalf("session override discarded the base TTL or supplied the wrong cookie: %v", login.Header.Values("Set-Cookie"))
	}
	client.Send(t, http.MethodGet, "/api/auth/me", nil, nil, 200)
}

func TestLegacyConfigReferencesKeepExistingDatabase(t *testing.T) {
	f := newFixture(t, noUpstream)
	stop := f.start(t, testkit.AdminPassword)
	stop()

	updateFixtureConfig(t, f, "server:", "paths:\n  database: unused.db\n  db_name: '${paths.database}'\nserver:")
	updateFixtureConfig(t, f, "file:dockery.db?", "file:${paths.db_name}?")
	updateFixtureConfig(t, f, "cookie_name: dockery_session", "cookie_name: '${session.cookie_name:dockery_legacy}'")
	configDir := filepath.Join(f.dir, "configs")
	if err := os.Mkdir(configDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(f.dir, f.config), filepath.Join(configDir, "00-base.yaml")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(configDir, "10-paths.yaml"), "paths:\n  database: dockery.db\n", 0600)
	f.config = "configs"

	// No bootstrap password is provided. Boot can only succeed with the
	// administrator from the database initialized above.
	f.start(t, "")
	client := testkit.NewClient(t, "http://"+f.address)
	login := client.Send(t, http.MethodPost, "/api/auth/login", testkit.Credentials("admin", testkit.AdminPassword), nil, 200)
	cookies := (&http.Response{Header: login.Header}).Cookies()
	if len(cookies) != 1 || cookies[0].Name != "dockery_legacy" {
		t.Fatalf("expected login to use the interpolated cookie name")
	}
}

func TestInvalidConfigReferencesFailBeforeOpeningDatabase(t *testing.T) {
	for _, tc := range []struct {
		name, data, diagnostic string
	}{
		{"missing key", "paths:\n  unused: other\n", "unresolved configuration reference"},
		{"reference cycle", "paths:\n  database: '${paths.link}'\n  link: '${paths.database}'\n", "cyclic configuration reference"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, noUpstream)
			updateFixtureConfig(t, f, "server:", tc.data+"server:")
			updateFixtureConfig(t, f, "file:dockery.db?", "file:${paths.database}.db?")
			output, err := f.command(t.Context(), "", "user", "list").CombinedOutput()
			if err == nil {
				t.Fatal("an unsafe database path was accepted")
			}
			testkit.RequireContains(t, string(output), tc.diagnostic)
			files, err := filepath.Glob(filepath.Join(f.dir, "*.db"))
			if err != nil || len(files) != 0 {
				t.Fatalf("unexpected SQLite files after a configuration error: %v (%v)", files, err)
			}
		})
	}
}

func TestBootstrapAndUserRecoveryCLI(t *testing.T) {
	f := newFixture(t, "http://127.0.0.1:1")
	for _, attempt := range []struct{ password, message string }{
		{"", "users table is empty"},
		{"weak", "ensure admin:"},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		output, err := f.command(ctx, attempt.password).CombinedOutput()
		cancel()
		if err == nil || ctx.Err() == context.DeadlineExceeded {
			t.Fatalf("fresh boot with invalid credentials must exit: %s (%v)", output, err)
		}
		testkit.RequireContains(t, string(output), attempt.message)
	}
	stop := f.start(t, testkit.AdminPassword)
	stop()
	stop = f.start(t, "another-bootstrap-password")
	client := testkit.NewClient(t, "http://"+f.address)
	testkit.Login(t, client, "admin", testkit.AdminPassword)
	users := testkit.Data[struct{ Items []testkit.User }](t, client.Send(t, "GET", "/api/users", nil, nil, 200))
	if len(users.Items) != 1 || users.Items[0].Role != "admin" {
		t.Fatalf("restart changed the bootstrapped account: %+v", users)
	}
	stop()
	for _, tc := range []struct {
		name    string
		args    []string
		stdin   string
		exit    int
		message string
	}{
		{"missing command", nil, "", 2, "Recovery commands:"},
		{"unknown command", []string{"unknown"}, "", 2, "Recovery commands:"},
		{"missing username", []string{"passwd"}, "", 2, "usage: user passwd <username>"},
		{"unknown user", []string{"passwd", "unknown"}, "", 1, "lookup:"},
		{"closed input", []string{"passwd", "admin"}, "", 1, "read password:"},
		{"weak password", []string{"passwd", "admin"}, "short\n", 1, "at least 8 characters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := f.command(t.Context(), "", append([]string{"user"}, tc.args...)...)
			cmd.Stdin = strings.NewReader(tc.stdin)
			output, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != tc.exit {
				t.Fatalf("expected exit %d, got %v: %s", tc.exit, err, output)
			}
			testkit.RequireContains(t, string(output), tc.message)
		})
	}
	list := f.command(t.Context(), "", "user", "list")
	output, err := list.CombinedOutput()
	if err != nil {
		t.Fatalf("user list: %v: %s", err, output)
	}
	testkit.RequireContains(t, string(output), "admin")
	const newPassword = "recovered-admin-password"
	reset := f.command(t.Context(), "", "user", "passwd", "admin")
	reset.Stdin = strings.NewReader(newPassword + "\n")
	if output, err := reset.CombinedOutput(); err != nil {
		t.Fatalf("user passwd: %v: %s", err, output)
	}
	f.start(t, "")
	client = testkit.NewClient(t, "http://"+f.address)
	client.Send(t, "POST", "/api/auth/login", testkit.Credentials("admin", testkit.AdminPassword), nil, 401)
	testkit.Login(t, client, "admin", newPassword)
}
