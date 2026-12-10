package integration

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync"
	"testing"
	"time"

	"dockery-tests/testkit"
)

const manifestPath = "/v2/" + repository + "/manifests/"
const guardPolicyPath = "/api/admin/registry-policy"
const firstManifest = `{"schemaVersion":2,"annotations":{"example.version":"first"}}`
const secondManifest = `{"schemaVersion":2,"annotations":{"example.version":"second"}}`

// manifestRegistry holds just the tag and manifest state that Distribution exposes.
// The optional PUT hook runs outside the mutex so tests can pause one upstream write.
type manifestRegistry struct {
	mu          sync.Mutex
	tags        map[string]string
	headCount   int
	putCount    int
	headFailure int
	beforePut   func(*http.Request, int) int
}

func (r *manifestRegistry) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	reference, ok := strings.CutPrefix(req.URL.Path, manifestPath)
	if !ok {
		http.NotFound(w, req)
		return
	}
	switch req.Method {
	case http.MethodHead:
		r.mu.Lock()
		r.headCount++
		digest := r.tags[reference]
		r.mu.Unlock()
		if r.headFailure != 0 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(r.headFailure)
			return
		}
		if digest == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Docker-Content-Digest", digest)
		w.WriteHeader(http.StatusOK)
	case http.MethodPut:
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "cannot read fixture manifest", http.StatusBadRequest)
			return
		}
		digest := manifestDigest(raw)
		tags := req.URL.Query()["tag"]
		if strings.HasPrefix(reference, "sha256:") {
			if digest != reference {
				http.Error(w, "fixture manifest did not match digest", http.StatusBadRequest)
				return
			}
		} else {
			tags = append(tags, reference)
		}
		r.mu.Lock()
		r.putCount++
		ordinal := r.putCount
		r.mu.Unlock()
		if r.beforePut != nil {
			if status := r.beforePut(req, ordinal); status != 0 {
				w.WriteHeader(status)
				return
			}
		}
		r.mu.Lock()
		for _, tag := range tags {
			r.tags[tag] = digest
		}
		r.mu.Unlock()
		w.Header().Set("Docker-Content-Digest", digest)
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func manifestDigest(body []byte) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256(body))
}

func (r *manifestRegistry) state() (int, int, map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.headCount, r.putCount, maps.Clone(r.tags)
}

func startProtectedRegistry(t *testing.T, registry *manifestRegistry, exclusions ...string) (fixture, testkit.Client, string) {
	t.Helper()
	if registry.tags == nil {
		registry.tags = make(map[string]string)
	}
	upstream := httptest.NewServer(registry)
	t.Cleanup(upstream.Close)
	f, api := startAPI(t, upstream.URL)
	testkit.Login(t, api, "admin", testkit.AdminPassword)
	api.Send(t, http.MethodPatch, guardPolicyPath, map[string]any{
		"version": 0, "prevent_tag_overwrite": true, "overwrite_exclusions": exclusions,
	}, nil, http.StatusOK)
	credential := token(t, api, "repository:"+repository+":push", basic("admin", testkit.AdminPassword))
	return f, api, credential
}

func manifestHeaders(credential string) http.Header {
	headers := http.Header{"Content-Type": {manifestType}}
	if credential != "" {
		headers.Set("Authorization", "Bearer "+credential)
	}
	return headers
}

type asyncResult struct {
	response testkit.Response
	err      error
}

func startManifestPut(t *testing.T, api testkit.Client, credential, reference string, body []byte) (<-chan struct{}, <-chan asyncResult) {
	t.Helper()
	return startRequest(t, api, http.MethodPut, manifestPath+reference, body, manifestHeaders(credential))
}

func startRequest(t *testing.T, api testkit.Client, method, path string, body []byte, headers http.Header) (<-chan struct{}, <-chan asyncResult) {
	t.Helper()
	sent := make(chan struct{})
	completed := make(chan asyncResult, 1)
	notifySent := sync.OnceFunc(func() { close(sent) })
	trace := &httptrace.ClientTrace{WroteRequest: func(httptrace.WroteRequestInfo) { notifySent() }}
	ctx := httptrace.WithClientTrace(t.Context(), trace)
	req, err := http.NewRequestWithContext(ctx, method, api.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if headers != nil {
		req.Header = headers.Clone()
	}
	go func() {
		resp, err := api.HTTP.Do(req)
		if err != nil {
			completed <- asyncResult{err: err}
			return
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		completed <- asyncResult{response: testkit.Response{Status: resp.StatusCode, Header: resp.Header, Body: raw}, err: err}
	}()
	return sent, completed
}

func awaitSignal[T any](t *testing.T, signal <-chan T, description string) T {
	t.Helper()
	select {
	case value := <-signal:
		return value
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", description)
		var zero T
		return zero
	}
}

func assertAsyncResult(t *testing.T, completed <-chan asyncResult, want int) testkit.Response {
	t.Helper()
	result := awaitSignal(t, completed, "HTTP response")
	if result.err != nil || result.response.Status != want {
		t.Fatalf("got HTTP %d, want %d; body=%s err=%v", result.response.Status, want, result.response.Body, result.err)
	}
	return result.response
}

func TestTagGuardSerializesWritesToTheSameTag(t *testing.T) {
	for _, tc := range []struct {
		name        string
		second      string
		firstError  int
		wantFirst   int
		wantSecond  int
		wantPuts    int
		wantContent string
	}{
		{"different manifests", secondManifest, 0, 201, 409, 1, firstManifest},
		{"same manifest", firstManifest, 0, 201, 201, 2, firstManifest},
		{"first upstream PUT fails", secondManifest, 500, 500, 201, 2, secondManifest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entered := make(chan struct{})
			release := make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			registry := &manifestRegistry{beforePut: func(req *http.Request, ordinal int) int {
				if ordinal == 1 {
					close(entered)
					select {
					case <-release:
					case <-req.Context().Done():
					}
					return tc.firstError
				}
				return 0
			}}
			_, api, credential := startProtectedRegistry(t, registry)
			_, firstDone := startManifestPut(t, api, credential, "release", []byte(firstManifest))
			awaitSignal(t, entered, "first write to upstream")
			sent, secondDone := startManifestPut(t, api, credential, "release", []byte(tc.second))
			awaitSignal(t, sent, "second request sent to Dockery while the first write is held")
			select {
			case result := <-secondDone:
				t.Fatalf("competing write returned before the first write finished: %+v", result)
			case <-time.After(100 * time.Millisecond):
				if heads, puts, _ := registry.state(); heads != 1 || puts != 1 {
					t.Fatalf("competing write reached upstream early: HEAD=%d PUT=%d", heads, puts)
				}
			}
			unblock()
			assertAsyncResult(t, firstDone, tc.wantFirst)
			second := assertAsyncResult(t, secondDone, tc.wantSecond)
			if tc.wantSecond == http.StatusConflict {
				assertDockerError(t, second, "DENIED")
			}
			heads, puts, tags := registry.state()
			if heads != 2 || puts != tc.wantPuts || tags["release"] != manifestDigest([]byte(tc.wantContent)) {
				t.Fatalf("upstream state: HEAD=%d PUT=%d tags=%v", heads, puts, tags)
			}
		})
	}
}

func TestTagGuardAllowsWritesToDifferentTagsAtTheSameTime(t *testing.T) {
	entered := make(chan string, 2)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	registry := &manifestRegistry{beforePut: func(req *http.Request, _ int) int {
		entered <- req.URL.Path
		select {
		case <-release:
		case <-req.Context().Done():
		}
		return 0
	}}
	_, api, credential := startProtectedRegistry(t, registry)
	_, first := startManifestPut(t, api, credential, "release-a", []byte(firstManifest))
	_, second := startManifestPut(t, api, credential, "release-b", []byte(secondManifest))
	pathA := awaitSignal(t, entered, "first upstream write")
	pathB := awaitSignal(t, entered, "different tag reaching the upstream while the first write is held")
	if pathA == pathB {
		t.Fatalf("expected concurrent upstream writes for distinct tags, got %s twice", pathA)
	}
	unblock()
	assertAsyncResult(t, first, http.StatusCreated)
	assertAsyncResult(t, second, http.StatusCreated)
}

func TestTagGuardCrossedMultiTagWritesComplete(t *testing.T) {
	registry := &manifestRegistry{}
	_, api, credential := startProtectedRegistry(t, registry)
	body := []byte(firstManifest)
	digest := manifestDigest(body)
	_, first := startManifestPut(t, api, credential, digest+"?tag=release-a&tag=release-b&tag=release-a", body)
	_, second := startManifestPut(t, api, credential, digest+"?tag=release-b&tag=release-a", body)
	assertAsyncResult(t, first, http.StatusCreated)
	assertAsyncResult(t, second, http.StatusCreated)
	heads, puts, tags := registry.state()
	if heads != 4 || puts != 2 || len(tags) != 2 || tags["release-a"] != digest || tags["release-b"] != digest {
		t.Fatalf("crossed writes: HEAD=%d PUT=%d tags=%v", heads, puts, tags)
	}
}

func TestTagGuardDeniesWritesWhenUpstreamHEADFails(t *testing.T) {
	registry := &manifestRegistry{headFailure: http.StatusInternalServerError}
	_, api, credential := startProtectedRegistry(t, registry)
	resp := api.Send(t, http.MethodPut, manifestPath+"release", []byte(firstManifest), manifestHeaders(credential), http.StatusServiceUnavailable)
	assertDockerError(t, resp, "DENIED")
	if resp.Header.Get("Retry-After") != "2" {
		t.Fatalf("expected the upstream retry delay, got %v", resp.Header)
	}
	if heads, puts, tags := registry.state(); heads != 1 || puts != 0 || len(tags) != 0 {
		t.Fatalf("upstream failure must not allow a manifest write: HEAD=%d PUT=%d tags=%v", heads, puts, tags)
	}
}

func TestTagGuardForwardsExplicitlyExcludedTags(t *testing.T) {
	registry := &manifestRegistry{tags: map[string]string{"latest": digestOne}}
	_, api, _ := startProtectedRegistry(t, registry, "latest")
	body := []byte(firstManifest)
	api.Send(t, http.MethodPut, manifestPath+"latest", body, manifestHeaders(""), http.StatusCreated)
	if heads, puts, tags := registry.state(); heads != 0 || puts != 1 || tags["latest"] != manifestDigest(body) {
		t.Fatalf("excluded tag did not reach the upstream as-is: HEAD=%d PUT=%d tags=%v", heads, puts, tags)
	}
}

func TestTagGuardRejectsInvalidTagsAndOversizedManifestsBeforeUpstream(t *testing.T) {
	registry := &manifestRegistry{}
	_, api, credential := startProtectedRegistry(t, registry)
	headers := manifestHeaders(credential)
	for _, invalidTag := range []string{"", "nested%2Ftag"} {
		resp := api.Send(t, http.MethodPut, manifestPath+"release?tag="+invalidTag, []byte(firstManifest), headers, 400)
		assertDockerError(t, resp, "TAG_INVALID")
		if resp.Header.Get("Docker-Distribution-Api-Version") != "registry/2.0" {
			t.Fatalf("tag validation lost the OCI response header: %v", resp.Header)
		}
	}
	tooLarge := bytes.Repeat([]byte{' '}, (16<<20)+1)
	assertDockerError(t, api.Send(t, http.MethodPut, manifestPath+"release", tooLarge, headers, 413), "MANIFEST_INVALID")
	if heads, puts, _ := registry.state(); heads != 0 || puts != 0 {
		t.Fatalf("invalid manifest request reached upstream: HEAD=%d PUT=%d", heads, puts)
	}
}

func TestTagGuardRejectsUnverifiableUpstreamDigest(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			w.WriteHeader(201)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/invalid") {
			w.Header().Set("Docker-Content-Digest", "not-a-digest")
		}
		w.WriteHeader(200)
	}))
	t.Cleanup(upstream.Close)
	_, api := startAPI(t, upstream.URL)
	testkit.Login(t, api, "admin", testkit.AdminPassword)
	api.Send(t, http.MethodPatch, guardPolicyPath, map[string]any{"version": 0, "prevent_tag_overwrite": true}, nil, 200)
	credential := token(t, api, "repository:"+repository+":push", basic("admin", testkit.AdminPassword))
	for _, tag := range []string{"missing", "invalid"} {
		assertDockerError(t, api.Send(t, http.MethodPut, manifestPath+tag, []byte(firstManifest), manifestHeaders(credential), 503), "DENIED")
	}
}

func TestTagGuardBlocksEncodedPathTricksAndMismatchedDigestPushes(t *testing.T) {
	firstDigest := manifestDigest([]byte(firstManifest))
	registry := &manifestRegistry{tags: map[string]string{"1.0.0": firstDigest}}
	_, api, credential := startProtectedRegistry(t, registry)
	headers := manifestHeaders(credential)

	// Percent-encoded characters in tag or repo must decode canonically and hit the immutable tag check.
	denied := api.Send(t, http.MethodPut, manifestPath+"%31.0.0", []byte(secondManifest), headers, http.StatusConflict)
	assertDockerError(t, denied, "DENIED")
	deniedRepo := api.Send(t, http.MethodPut, "/v2/org/team/%61pp/manifests/1.0.0", []byte(secondManifest), headers, http.StatusConflict)
	assertDockerError(t, deniedRepo, "DENIED")

	// Encoded slashes and dot-segments on /v2/* write paths must be rejected, never redirected or bypassed.
	for _, nonCanonical := range []string{
		"/v2/org%2Fteam/app/manifests/1.0.0",
		"/v2/org/team/app/manifests/nested%2F1.0.0",
		"/v2/org/team/app/manifests%2F1.0.0",
		"/v2/org/team/app/manifests/dummy/../1.0.0",
		"/v2/org/team/app/blobs/../../app/manifests/1.0.0",
	} {
		api.Send(t, http.MethodPut, nonCanonical, []byte(secondManifest), headers, http.StatusNotFound)
	}

	// Pushing by digest with ?tag=1.0.0 where reference matches existing digest but body differs must fail DIGEST_INVALID before upstream.
	mismatch := api.Send(t, http.MethodPut, manifestPath+firstDigest+"?tag=1.0.0", []byte(secondManifest), headers, http.StatusBadRequest)
	assertDockerError(t, mismatch, "DIGEST_INVALID")

	if _, puts, tags := registry.state(); puts != 0 || tags["1.0.0"] != firstDigest {
		t.Fatalf("immutable tag 1.0.0 was modified or reached upstream: PUT=%d tags=%v", puts, tags)
	}
}
