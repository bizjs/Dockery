package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dockery-tests/testkit"
)

const repo = "org/team/app"
const multiArchRepo = "org/team/multiarch"

type dockerCLI struct {
	env []string
}

func (d dockerCLI) run(t testing.TB, input string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = d.env
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (d dockerCLI) must(t testing.TB, input string, args ...string) string {
	t.Helper()
	out, err := d.run(t, input, args...)
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(out)
}

func (d dockerCLI) isolated(t *testing.T, host string) dockerCLI {
	t.Helper()
	return dockerCLI{env: append(os.Environ(), "DOCKER_CONFIG="+t.TempDir(), "DOCKER_CONTEXT=", "DOCKER_HOST="+host)}
}

func dockerEndpoint(t *testing.T, docker dockerCLI) string {
	t.Helper()
	if host := os.Getenv("DOCKER_HOST"); host != "" && os.Getenv("DOCKER_CONTEXT") == "" {
		return host
	}
	return docker.must(t, "", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
}

func startDockeryStack(t *testing.T, docker dockerCLI, overrides ...string) (string, string) {
	t.Helper()
	image := os.Getenv("DOCKERY_E2E_IMAGE")
	if image == "" {
		image = "dockery:test-e2e"
	}
	docker.must(t, "", "image", "inspect", "--format", "{{.Id}}", image)
	address := testkit.LoopbackAddress(t)
	baseURL := "http://" + address
	container := fmt.Sprintf("dockery-e2e-%d-%s", os.Getpid(), strings.TrimPrefix(address, "127.0.0.1:"))
	args := []string{"run", "--detach", "--name", container, "--publish", address + ":5000",
		"--env", "DOCKERY_ADMIN_USERNAME=admin", "--env", "DOCKERY_ADMIN_PASSWORD=" + testkit.AdminPassword,
		"--env", "DOCKERY_PUBLIC_URL=" + baseURL}
	for _, override := range overrides {
		args = append(args, "--env", override)
	}
	docker.must(t, "", append(args, image)...)
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := docker.run(t, "", "logs", "--tail", "40", container)
			t.Logf("Dockery container logs:\n%s", out)
		}
		if out, err := docker.run(t, "", "rm", "-f", "-v", container); err != nil {
			t.Errorf("remove test container: %v\n%s", err, out)
		}
	})
	waitForStack(t, baseURL)
	return container, baseURL
}

func TestDockeryStack(t *testing.T) {
	docker := dockerCLI{}
	container, baseURL := startDockeryStack(t, docker)
	address := strings.TrimPrefix(baseURL, "http://")
	admin := testkit.NewClient(t, baseURL)
	challenge := admin.Send(t, "GET", "/v2/", nil, nil, 401)
	testkit.RequireContains(t, challenge.Header.Get("WWW-Authenticate"), `realm="`+baseURL+`/token"`)
	admin.Send(t, "POST", "/api/internal/registry-events", nil, nil, 404)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)

	endpoint := dockerEndpoint(t, docker)
	adminCLI := docker.isolated(t, endpoint)
	t.Cleanup(func() {
		for _, tag := range []string{"1.0.0", "2.0.0", "2.0.0-alias", "view-denied"} {
			_, _ = docker.run(t, "", "image", "rm", address+"/"+repo+":"+tag)
		}
	})
	if !t.Run("DockerClientRegistryAndTagGuard", func(t *testing.T) {
		testRegistry(t, docker, adminCLI, admin, address, endpoint)
	}) {
		return // The browser flow needs the images seeded by the Docker client.
	}
	t.Run("BrowserWorkflows", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "pnpm", "exec", "playwright", "test")
		cmd.Env = append(os.Environ(), "DOCKERY_E2E_URL="+baseURL, "DOCKERY_TEST_ADMIN_PASSWORD="+testkit.AdminPassword,
			"DOCKERY_TEST_REPOSITORY="+repo, "DOCKERY_TEST_MULTIARCH_REPOSITORY="+multiArchRepo, "DOCKERY_TEST_USER_PASSWORD="+testkit.UserPassword)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("Playwright: %v\n%s", err, out)
		}
		t.Logf("Playwright:\n%s", out)
	})
	t.Run("RegistryRoutesKeepEncodedRepositoryBoundaries", func(t *testing.T) {
		const name = "route-check/app"
		const nested = name + "/manifests"
		adminCLI.must(t, testkit.AdminPassword+"\n", "login", address, "--username", "admin", "--password-stdin")
		for _, ref := range []string{address + "/" + name + ":tags", address + "/" + nested + ":release"} {
			t.Cleanup(func() { _, _ = docker.run(t, "", "image", "rm", ref) })
			docker.must(t, "", "tag", address+"/"+repo+":1.0.0", ref)
			adminCLI.must(t, "", "push", ref)
		}

		manifest := admin.Send(t, http.MethodGet, "/api/registry/"+name+"/manifests/tags", nil, nil, 200)
		if !strings.HasPrefix(manifest.Header.Get("Docker-Content-Digest"), "sha256:") {
			t.Fatalf("expected a manifest response, got %s", manifest.Body)
		}
		tags := testkit.Data[struct {
			Name string
			Tags []string
		}](t, admin.Send(t, http.MethodGet, "/api/registry/"+url.PathEscape(nested)+"/tags", nil, nil, 200))
		if tags.Name != nested || len(tags.Tags) != 1 || tags.Tags[0] != "release" {
			t.Fatalf("expected the nested repository tag list, got %+v", tags)
		}
	})
	t.Run("RestartPreservesRegistrySecretAndData", func(t *testing.T) {
		secretBefore := registrySecret(t, docker, container)
		const uploadRepo = "resume/blob"
		uploadURL := "/v2/" + uploadRepo + "/blobs/uploads/"
		headers := blobUploadHeaders(t, admin, uploadRepo)
		started := admin.Send(t, http.MethodPost, uploadURL, nil, headers, 202)
		chunk := []byte("resume this upload after the registry process restarts\n")
		patched := admin.Send(t, http.MethodPatch, registryLocation(t, baseURL, started), chunk, headers, 202)
		docker.must(t, "", "restart", container)
		waitForStack(t, baseURL)
		if secretBefore != registrySecret(t, docker, container) {
			t.Fatal("registry HTTP secret changed on restart")
		}
		restarted := testkit.NewClient(t, baseURL)
		testkit.Login(t, restarted, "admin", testkit.AdminPassword)
		policy := testkit.Data[struct {
			Protection bool `json:"prevent_tag_overwrite"`
		}](t, restarted.Send(t, "GET", "/api/admin/registry-policy", nil, nil, 200))
		if !policy.Protection {
			t.Fatal("tag protection did not persist across restart")
		}
		digest := fmt.Sprintf("sha256:%x", sha256.Sum256(chunk))
		resume := registryLocation(t, baseURL, patched)
		query, err := url.ParseRequestURI(resume)
		if err != nil {
			t.Fatal(err)
		}
		params := query.Query()
		params.Set("digest", digest)
		query.RawQuery = params.Encode()
		completed := restarted.Send(t, http.MethodPut, query.RequestURI(), nil, headers, 201)
		if completed.Header.Get("Docker-Content-Digest") != digest {
			t.Fatalf("resumed upload reported unexpected digest: %v", completed.Header)
		}
		stored := restarted.Send(t, http.MethodGet, "/v2/"+uploadRepo+"/blobs/"+digest, nil, headers, 200)
		if !bytes.Equal(stored.Body, chunk) {
			t.Fatal("blob resumed after restart was not stored intact")
		}
		adminCLI.must(t, "", "pull", address+"/"+repo+":1.0.0")
	})
}

func blobUploadHeaders(t *testing.T, client testkit.Client, repository string) http.Header {
	t.Helper()
	credential := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:"+testkit.AdminPassword))
	scope := url.QueryEscape("repository:" + repository + ":pull,push")
	issued := client.Send(t, http.MethodGet, "/token?scope="+scope, nil, http.Header{"Authorization": {credential}}, 200)
	token := testkit.Decode[struct{ Token string }](t, issued.Body).Token
	if token == "" {
		t.Fatal("expected a registry upload token")
	}
	return http.Header{"Authorization": {"Bearer " + token}, "Content-Type": {"application/octet-stream"}}
}

func registryLocation(t *testing.T, baseURL string, response testkit.Response) string {
	t.Helper()
	location := response.Header.Get("Location")
	path := strings.TrimPrefix(location, baseURL)
	if !strings.HasPrefix(path, "/v2/") {
		t.Fatalf("unexpected upload location %q", location)
	}
	return path
}

func TestDeploymentOverridesReachRegistryAndTagGuard(t *testing.T) {
	docker := dockerCLI{}
	const realm = "https://auth.example.test/custom/token"
	container, baseURL := startDockeryStack(t, docker,
		"REGISTRY_AUTH_TOKEN_REALM= "+realm+" ", "REGISTRY_HTTP_SECRET=dockery-e2e-upload-secret-override")
	client := testkit.NewClient(t, baseURL)
	challenge := client.Send(t, http.MethodGet, "/v2/", nil, nil, 401)
	testkit.RequireContains(t, challenge.Header.Get("WWW-Authenticate"), fmt.Sprintf(`realm=%q`, realm))
	testkit.Login(t, client, "admin", testkit.AdminPassword)
	client.Send(t, http.MethodPatch, "/api/admin/registry-policy", map[string]any{"prevent_tag_overwrite": true, "version": 0}, nil, 200)
	guard := client.Send(t, http.MethodPut, "/v2/"+repo+"/manifests/latest", []byte(`{"schemaVersion":2}`), nil, 401)
	testkit.RequireContains(t, guard.Header.Get("WWW-Authenticate"), fmt.Sprintf(`realm=%q`, realm))
	docker.must(t, "", "exec", container, "sh", "-c", "test ! -e /data/config/registry-secret")

	// Verify Caddy trusts private-range proxy hops (Docker bridge) and records the real client IP in audit logs.
	client.Send(t, http.MethodPost, "/api/auth/login",
		map[string]string{"username": "admin", "password": testkit.AdminPassword},
		http.Header{"X-Forwarded-For": {"203.0.113.42"}}, http.StatusOK)
	audit := testkit.Data[struct {
		Items []struct {
			Action   string `json:"action"`
			ClientIP string `json:"client_ip"`
		} `json:"items"`
	}](t, client.Send(t, http.MethodGet, "/api/audit?action=auth.login.success&limit=1", nil, nil, http.StatusOK))
	if len(audit.Items) != 1 || audit.Items[0].ClientIP != "203.0.113.42" {
		t.Fatalf("expected forwarded client IP 203.0.113.42 in audit log, got %+v", audit.Items)
	}
}

func waitForStack(t *testing.T, baseURL string) {
	t.Helper()
	testkit.Await(t, 60*time.Second, "API and Distribution through Caddy", func() bool {
		return testkit.Ready(baseURL, "/readyz", 200) && testkit.Ready(baseURL, "/v2/", 401)
	})
}

func testRegistry(t *testing.T, docker, adminCLI dockerCLI, admin testkit.Client, address, endpoint string) {
	t.Helper()
	ref := address + "/" + repo
	first, second, secondAlias, deniedRef := ref+":1.0.0", ref+":2.0.0", ref+":2.0.0-alias", ref+":view-denied"
	adminCLI.must(t, testkit.AdminPassword+"\n", "login", address, "--username", "admin", "--password-stdin")
	buildImage(t, docker, first, "fixture version 1\n")
	buildImage(t, docker, second, "fixture version 2\n")
	docker.must(t, "", "tag", second, secondAlias)
	adminCLI.must(t, "", "push", first)
	adminCLI.must(t, "", "push", second)
	adminCLI.must(t, "", "push", secondAlias)
	waitForCatalog(t, admin, "three published tags", func(item testkit.CatalogItem) bool {
		return item.TagCount == 3 && item.Tag == "2.0.0"
	})

	base := "/api/registry/" + repo + "/manifests/"
	digest := admin.Send(t, "GET", base+"1.0.0", nil, nil, 200).Header.Get("Docker-Content-Digest")
	if !strings.HasPrefix(digest, "sha256:") {
		t.Fatalf("invalid digest for original tag: %q", digest)
	}
	admin.Send(t, "PATCH", "/api/admin/registry-policy", map[string]any{
		"version": 0, "prevent_tag_overwrite": true,
	}, nil, 200)
	adminCLI.must(t, "", "push", first) // Same digest can be sent again.
	docker.must(t, "", "tag", second, first)
	out, err := adminCLI.run(t, "", "push", first)
	if err == nil {
		t.Fatalf("TagGuard allowed replacing an existing tag: %s", out)
	}
	testkit.RequireContains(t, strings.ToLower(out), "tag is immutable")

	// Verify through Caddy that encoded tags, encoded slashes, dot-segments, and
	// mismatched digest PUTs cannot bypass TagGuard to overwrite tag 1.0.0.
	verifyCaddyTagGuardBypassesBlocked(t, admin, digest)

	// Seed a real multi-arch OCI Image Index (linux/amd64 + linux/arm64) in Distribution for browser verification.
	seedMultiArchIndex(t, admin, admin.BaseURL)

	reader := testkit.CreateUser(t, admin, "cli-reader", "view")
	admin.Send(t, "POST", fmt.Sprintf("/api/users/%d/permissions", reader.ID), map[string][]string{"repo_patterns": {repo}}, nil, 200)
	readerCLI := docker.isolated(t, endpoint)
	readerCLI.must(t, testkit.UserPassword+"\n", "login", address, "--username", reader.Username, "--password-stdin")
	docker.must(t, "", "image", "rm", first)
	pulled := readerCLI.must(t, "", "pull", first)
	testkit.RequireContains(t, pulled, "Digest: "+digest)
	docker.must(t, "", "tag", second, deniedRef)
	out, err = readerCLI.run(t, "", "push", deniedRef)
	if err == nil {
		t.Fatalf("read-only user pushed a tag: %s", out)
	}
	if lower := strings.ToLower(out); !strings.Contains(lower, "denied") && !strings.Contains(lower, "insufficient_scope") {
		t.Fatalf("expected push authorization failure, got %s", out)
	}
	waitForCatalog(t, admin, "pull count from Distribution callback", func(item testkit.CatalogItem) bool { return item.Pulls > 0 })
}

func waitForCatalog(t *testing.T, c testkit.Client, description string, matches func(testkit.CatalogItem) bool) {
	t.Helper()
	testkit.Await(t, 20*time.Second, description, func() bool {
		for _, item := range testkit.Catalog(t, c) {
			if item.Repo == repo && matches(item) {
				return true
			}
		}
		return false
	})
}

func buildImage(t *testing.T, docker dockerCLI, tag, payload string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "payload"), []byte(payload), 0600); err != nil {
		t.Fatal(err)
	}
	docker.must(t, "FROM scratch\nCOPY payload /payload\n", "build", "--provenance=false", "--sbom=false", "-t", tag, "-f", "-", dir)
}

func registrySecret(t *testing.T, docker dockerCLI, container string) string {
	t.Helper()
	secret := docker.must(t, "", "exec", container, "cat", "/data/config/registry-secret")
	if len(secret) != 64 {
		t.Fatal("expected a generated 64-character registry HTTP secret")
	}
	return secret
}

func verifyCaddyTagGuardBypassesBlocked(t *testing.T, admin testkit.Client, originalDigest string) {
	t.Helper()
	pushHeaders := blobUploadHeaders(t, admin, repo)
	pushHeaders.Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
	replacement := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json"}`)

	// Percent-encoded characters in tag or repository must still hit TagGuard's immutable check (409).
	admin.Send(t, http.MethodPut, "/v2/"+repo+"/manifests/%31.0.0", replacement, pushHeaders, http.StatusConflict)
	admin.Send(t, http.MethodPut, "/v2/org/team/%61pp/manifests/1.0.0", replacement, pushHeaders, http.StatusConflict)

	// Dot-segments and encoded slashes on PUT /v2/* must be routed by Caddy to TagGuard and rejected (404), never reaching Distribution.
	for _, trickPath := range []string{
		"/v2/" + repo + "/manifests/dummy/../1.0.0",
		"/v2/" + repo + "/blobs/../../app/manifests/1.0.0",
		"/v2/org%2Fteam/app/manifests/1.0.0",
		"/v2/" + repo + "/manifests%2F1.0.0",
	} {
		admin.Send(t, http.MethodPut, trickPath, replacement, pushHeaders, http.StatusNotFound)
	}

	// Mismatched body against existing digest with ?tag=1.0.0 must be rejected with 400 DIGEST_INVALID.
	admin.Send(t, http.MethodPut, "/v2/"+repo+"/manifests/"+originalDigest+"?tag=1.0.0", replacement, pushHeaders, http.StatusBadRequest)

	// Confirm tag 1.0.0 still resolves to originalDigest in Distribution.
	current := admin.Send(t, http.MethodGet, "/api/registry/"+repo+"/manifests/1.0.0", nil, nil, http.StatusOK).Header.Get("Docker-Content-Digest")
	if current != originalDigest {
		t.Fatalf("tag 1.0.0 digest changed after bypass attempts: got %q, want %q", current, originalDigest)
	}
}

func seedMultiArchIndex(t *testing.T, admin testkit.Client, baseURL string) {
	t.Helper()
	headers := blobUploadHeaders(t, admin, multiArchRepo)
	authOnly := http.Header{"Authorization": headers.Values("Authorization")}

	uploadBlob := func(content []byte) string {
		digest := fmt.Sprintf("sha256:%x", sha256.Sum256(content))
		started := admin.Send(t, http.MethodPost, "/v2/"+multiArchRepo+"/blobs/uploads/", nil, headers, http.StatusAccepted)
		loc := registryLocation(t, baseURL, started)
		parsed, err := url.ParseRequestURI(loc)
		if err != nil {
			t.Fatal(err)
		}
		q := parsed.Query()
		q.Set("digest", digest)
		parsed.RawQuery = q.Encode()
		admin.Send(t, http.MethodPut, parsed.RequestURI(), content, headers, http.StatusCreated)
		return digest
	}

	layerAmd64 := []byte("multiarch-layer-amd64-payload")
	layerArm64 := []byte("multiarch-layer-arm64-payload-extended")
	cfgAmd64 := []byte(`{"created":"2026-06-01T10:00:00Z","architecture":"amd64","os":"linux","config":{},"rootfs":{"type":"layers","diff_ids":[]}}`)
	cfgArm64 := []byte(`{"created":"2026-06-02T10:00:00Z","architecture":"arm64","os":"linux","config":{},"rootfs":{"type":"layers","diff_ids":[]}}`)

	layerAmd64Digest := uploadBlob(layerAmd64)
	layerArm64Digest := uploadBlob(layerArm64)
	cfgAmd64Digest := uploadBlob(cfgAmd64)
	cfgArm64Digest := uploadBlob(cfgArm64)

	putChildManifest := func(cfgDigest string, cfgSize int, layerDigest string, layerSize int) (string, int) {
		raw := []byte(fmt.Sprintf(
			`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":%q,"size":%d},"layers":[{"mediaType":"application/vnd.oci.image.layer.v1.tar","digest":%q,"size":%d}]}`,
			cfgDigest, cfgSize, layerDigest, layerSize,
		))
		digest := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
		h := authOnly.Clone()
		h.Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
		admin.Send(t, http.MethodPut, "/v2/"+multiArchRepo+"/manifests/"+digest, raw, h, http.StatusCreated)
		return digest, len(raw)
	}

	amd64ManifestDigest, amd64ManifestSize := putChildManifest(cfgAmd64Digest, len(cfgAmd64), layerAmd64Digest, len(layerAmd64))
	arm64ManifestDigest, arm64ManifestSize := putChildManifest(cfgArm64Digest, len(cfgArm64), layerArm64Digest, len(layerArm64))

	indexRaw := []byte(fmt.Sprintf(
		`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"size":%d,"platform":{"os":"linux","architecture":"amd64"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"size":%d,"platform":{"os":"linux","architecture":"arm64"}}]}`,
		amd64ManifestDigest, amd64ManifestSize, arm64ManifestDigest, arm64ManifestSize,
	))
	indexHeaders := authOnly.Clone()
	indexHeaders.Set("Content-Type", "application/vnd.oci.image.index.v1+json")
	admin.Send(t, http.MethodPut, "/v2/"+multiArchRepo+"/manifests/v1.0.0", indexRaw, indexHeaders, http.StatusCreated)

	testkit.Await(t, 20*time.Second, "multi-arch repository in catalog cache", func() bool {
		for _, item := range testkit.Catalog(t, admin) {
			if item.Repo == multiArchRepo && item.TagCount == 1 && item.Tag == "v1.0.0" {
				return true
			}
		}
		return false
	})
}
