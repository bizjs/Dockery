package integration

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dockery-tests/testkit"
)

var apiBinary string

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
	build := exec.CommandContext(ctx, "go", "build", "-o", apiBinary, "./cmd/api")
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
}

func newFixture(t *testing.T, upstream string) fixture {
	t.Helper()
	f := fixture{dir: t.TempDir(), address: testkit.LoopbackAddress(t)}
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
	cmd := exec.CommandContext(ctx, apiBinary, append([]string{"-conf", "config.yaml"}, args...)...)
	cmd.Dir = f.dir
	cmd.Env = append(os.Environ(), "DOCKERY_ADMIN_USERNAME=admin", "DOCKERY_ADMIN_PASSWORD="+password,
		"REGISTRY_AUTH_TOKEN_REALM=", "DOCKERY_PUBLIC_URL=http://"+f.address)
	cmd.Env = append(cmd.Env, f.env...)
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
