package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dockery-tests/testkit"
)

const indexMediaType = "application/vnd.oci.image.index.v1+json"

func TestRegistryResolvesMultiPlatformAndPartialTagDetails(t *testing.T) {
	const indexDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const armCreated = "2026-01-03T00:00:00Z"
	attestation := "sha256:" + strings.Repeat("4", 64)
	missingChild := "sha256:" + strings.Repeat("5", 64)
	armConfig := "sha256:" + strings.Repeat("6", 64)
	attestationConfig := "sha256:" + strings.Repeat("7", 64)
	tags := []string{"latest", "single", "missing"}
	for i := range 12 {
		tags = append(tags, fmt.Sprintf("index-%02d", i))
	}
	type platform struct {
		OS           string `json:"os"`
		Architecture string `json:"architecture"`
		Variant      string `json:"variant,omitempty"`
	}
	type descriptor struct {
		Digest   string   `json:"digest"`
		Size     int      `json:"size"`
		Platform platform `json:"platform"`
	}
	index := []descriptor{
		{digestOne, 11, platform{OS: "linux", Architecture: "amd64"}},
		{digestTwo, 12, platform{OS: "linux", Architecture: "arm64", Variant: "v8"}},
		{attestation, 13, platform{OS: "unknown", Architecture: "unknown"}},
		{missingChild, 14, platform{OS: "linux", Architecture: "riscv64"}},
	}
	manifest := func(config string, configSize, layerSize int) map[string]any {
		return map[string]any{
			"schemaVersion": 2, "mediaType": manifestType,
			"config": map[string]any{"digest": config, "size": configSize},
			"layers": []map[string]any{{"digest": digestOne, "size": layerSize}},
		}
	}
	blob := map[string]any{
		"created": "2026-01-02T00:00:00Z", "architecture": "amd64", "os": "linux",
		"config": map[string]any{
			"Cmd": []string{"/bin/example"}, "Env": []string{"MODE=fixture"}, "WorkingDir": "/app",
			"Labels": map[string]string{"example": "fixture"}, "ExposedPorts": map[string]any{"8080/tcp": map[string]any{}, "443/tcp": map[string]any{}},
		},
		"history": []map[string]any{{"created_by": "ENV MODE=fixture", "empty_layer": true}, {"created_by": "COPY artifact /app"}},
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(401)
			return
		}
		request := strings.TrimPrefix(r.URL.Path, "/v2/"+repository+"/")
		switch request {
		case "tags/list":
			writeJSON(w, map[string]any{"name": repository, "tags": tags})
		case "manifests/latest":
			w.Header().Set("Docker-Content-Digest", indexDigest)
			writeJSON(w, map[string]any{"schemaVersion": 2, "mediaType": indexMediaType, "manifests": index})
		case "manifests/single", "manifests/" + digestOne:
			w.Header().Set("Docker-Content-Digest", digestOne)
			writeJSON(w, manifest(configDigest, 20, 100))
		case "manifests/" + digestTwo:
			writeJSON(w, manifest(armConfig, 30, 200))
		case "manifests/" + attestation:
			writeJSON(w, manifest(attestationConfig, 10, 5))
		case "blobs/" + configDigest:
			writeJSON(w, blob)
		case "blobs/" + armConfig:
			writeJSON(w, map[string]string{"created": armCreated, "architecture": "arm64", "os": "linux"})
		case "blobs/" + attestationConfig:
			writeJSON(w, map[string]string{"created": "2030-01-01T00:00:00Z", "architecture": "unknown", "os": "unknown"})
		default:
			if strings.HasPrefix(request, "manifests/index-") {
				// Exercise the child pool while the outer tag pool is fully occupied.
				writeJSON(w, map[string]any{"schemaVersion": 2, "mediaType": indexMediaType, "manifests": index})
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	f, admin := startAPI(t, upstream.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	admin.HTTP.Timeout = 8 * time.Second
	base := "/api/registry/" + repository
	resp := admin.Send(t, http.MethodGet, base+"/manifests/latest", nil, nil, 200)
	view := testkit.Data[struct {
		ImageSize int
		Created   string
		Manifests []struct{ Size, ImageSize int }
	}](t, resp)
	if resp.Header.Get("Docker-Content-Digest") != indexDigest || view.ImageSize != 365 || view.Created != armCreated || len(view.Manifests) != 4 {
		t.Fatalf("manifest index did not preserve digest, enriched size or runtime build date: %+v", view)
	}
	for i, size := range []int{120, 230, 15, 0} {
		if view.Manifests[i].ImageSize != size || view.Manifests[i].Size != index[i].Size {
			t.Fatalf("child %d should retain descriptor size with a separate image size: %+v", i, view.Manifests[i])
		}
	}
	type tagDetail struct {
		ImageName, Tag, Digest, ID, Created, Architecture, WorkingDir string
		Size, Layers                                                  int
		Cmd, Env, ExposedPorts                            []string
		Labels                                            map[string]string
		Platforms                                         []descriptor
		History                                           []struct {
			EmptyLayer bool `json:"empty_layer"`
			ID         string
			Size       int
		}
	}
	details := testkit.Data[struct{ Items []tagDetail }](t, admin.Send(t, http.MethodGet, base+"/tags/details", nil, nil, 200)).Items
	if len(details) != len(tags) {
		t.Fatalf("partial upstream failure discarded tag details: got %d, want %d", len(details), len(tags))
	}
	for i, row := range details {
		if row.Tag != tags[i] || row.ImageName != repository {
			t.Fatalf("tag result %d lost its original order or repo: %+v", i, row)
		}
	}
	multi, single, missing := details[0], details[1], details[2]
	if multi.Digest != indexDigest || multi.ID != "" || multi.Created != armCreated || multi.Size != 379 || len(multi.Platforms) != 4 || multi.Platforms[1].Digest != digestTwo || multi.Platforms[3].Size != 14 {
		t.Fatalf("unexpected multi-platform tag composition: %+v", multi)
	}
	if single.Digest != digestOne || single.ID != configDigest || single.Size != 120 || single.Layers != 1 || single.Architecture != "amd64" || single.WorkingDir != "/app" ||
		!slices.Equal(single.Cmd, []string{"/bin/example"}) || !slices.Equal(single.Env, []string{"MODE=fixture"}) ||
		!slices.Equal(single.ExposedPorts, []string{"443/tcp", "8080/tcp"}) || single.Labels["example"] != "fixture" ||
		len(single.History) != 2 || !single.History[0].EmptyLayer || single.History[0].ID != "" ||
		single.History[1].ID != digestOne || single.History[1].Size != 100 {
		t.Fatalf("single-platform config or history changed: %+v", single)
	}
	if missing.Digest != "" || missing.ID != "" || missing.Size != 0 || missing.Created != "" || len(missing.Platforms) != 0 {
		t.Fatalf("unavailable tag should have a minimal fallback row: %+v", missing)
	}
	notifications(t, f, admin)(notification("indexed-image", "push", repository, indexMediaType))
	testkit.Await(t, 8*time.Second, "multi-platform index in the catalog cache", func() bool {
		page := testkit.Data[struct {
			Items []struct {
				Size      int
				Created   string
				Platforms []platform
			}
		}](t, admin.Send(t, http.MethodGet, "/api/registry/overview", nil, nil, 200))
		return len(page.Items) == 1 && page.Items[0].Size == 365 && page.Items[0].Created == armCreated &&
			len(page.Items[0].Platforms) == 4 && page.Items[0].Platforms[1].Architecture == "arm64"
	})
}

func TestRegistryDeletePreservesCacheOnFailureAndRemovesTagAliases(t *testing.T) {
	registry := &registryFixture{blockCatalog: true, tags: map[string]map[string]string{
		repository: {"latest": digestOne, "stable": digestOne, "2.0.0": digestTwo},
	}}
	var failedDelete bool
	var mu sync.Mutex
	var deletes []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead && strings.HasSuffix(r.URL.Path, "/missing-digest") {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodDelete {
			mu.Lock()
			deletes = append(deletes, r.URL.Path)
			fail := failedDelete
			mu.Unlock()
			if fail {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
		}
		registry.ServeHTTP(w, r)
	}))
	t.Cleanup(upstream.Close)
	f, admin := startAPI(t, upstream.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	notifications(t, f, admin)(notification("published", "push", repository, manifestType))
	awaitCatalog(t, admin, 3, "latest", 0)
	writer := testkit.CreateUser(t, admin, "delete-writer", "write")
	admin.Send(t, http.MethodPost, fmt.Sprintf("/api/users/%d/permissions", writer.ID), map[string][]string{"repo_patterns": {repository}}, nil, 200)
	client := testkit.NewClient(t, admin.BaseURL)
	testkit.Login(t, client, writer.Username, testkit.UserPassword)
	base := "/api/registry/" + repository + "/manifests/"
	client.Send(t, http.MethodDelete, "/api/registry/ungranted/app/manifests/latest", nil, nil, 403)
	for _, expected := range []string{digestTwo, "", digestOne + "&expected_digest=" + digestTwo} {
		assertBusinessError(t, client.Send(t, http.MethodDelete, base+"latest?expected_digest="+expected, nil, nil, 409), 40903)
	}
	client.Send(t, http.MethodDelete, base+"unknown", nil, nil, 404)
	client.Send(t, http.MethodDelete, base+"missing-digest", nil, nil, 500)
	mu.Lock()
	prior := len(deletes)
	failedDelete = true
	mu.Unlock()
	if prior != 0 {
		t.Fatalf("unresolved or unauthorized deletes reached upstream: %d", prior)
	}
	assertBusinessError(t, client.Send(t, http.MethodDelete, base+"latest", nil, nil, 405), 50000)
	if items := testkit.Catalog(t, admin); len(items) != 1 || items[0].TagCount != 3 || items[0].Tag != "latest" {
		t.Fatalf("failed deletion mutated the catalog: %+v", items)
	}
	mu.Lock()
	failedDelete = false
	mu.Unlock()
	deleted := testkit.Data[map[string]string](t, client.Send(t, http.MethodDelete, base+"stable?expected_digest="+digestOne, nil, nil, 200))
	if deleted["digest"] != digestOne {
		t.Fatalf("tag did not resolve to shared digest: %v", deleted)
	}
	items := testkit.Catalog(t, admin)
	if len(items) != 1 || items[0].TagCount != 1 || items[0].Tag != "2.0.0" {
		t.Fatalf("deleting a shared digest must remove all aliases before the response: %+v", items)
	}
	mu.Lock()
	calls := slices.Clone(deletes)
	mu.Unlock()
	if !slices.Equal(calls, []string{manifestPath + digestOne, manifestPath + digestOne}) {
		t.Fatalf("delete was not forwarded by digest: %v", calls)
	}
	audit := testkit.Data[queriedAudit](t, admin.Send(t, http.MethodGet, "/api/audit?action=image.deleted", nil, nil, 200))
	if audit.Total != 1 || len(audit.Items) != 1 || audit.Items[0].Actor != writer.Username || audit.Items[0].Detail["digest"] != digestOne {
		t.Fatalf("successful delete audit should report the actor and shared digest: %+v", audit)
	}
}

func TestRegistryWebhookEnforcesPayloadLimitBeforeProcessing(t *testing.T) {
	f, client := startAPI(t, noUpstream)
	secret, err := os.ReadFile(filepath.Join(f.dir, "webhook-secret"))
	if err != nil {
		t.Fatal(err)
	}
	const callback = "/api/internal/registry-events"
	headers := http.Header{
		"Authorization": {"Bearer " + strings.TrimSpace(string(secret))},
		"Content-Type":  {"application/vnd.docker.distribution.events.v1+json"},
	}
	client.Send(t, http.MethodPost, callback, []byte(`{"events":`), nil, 401)
	client.Send(t, http.MethodPost, callback, []byte(`{"events":`), headers, 400)
	valid, err := json.Marshal(map[string]any{"events": []string{}})
	if err != nil {
		t.Fatal(err)
	}
	atLimit := append(valid, bytes.Repeat([]byte{' '}, (1<<20)-len(valid))...)
	client.Send(t, http.MethodPost, callback, atLimit, headers, 200)
	client.Send(t, http.MethodPost, callback, append(atLimit, ' '), headers, 413)
}

func TestOverviewPaginationBoundsForBothAuthorizationPaths(t *testing.T) {
	f, admin := startAPI(t, noUpstream)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	reader := testkit.CreateUser(t, admin, "pagination-reader", "view")
	admin.Send(t, http.MethodPost, fmt.Sprintf("/api/users/%d/permissions", reader.ID), map[string][]string{"repo_patterns": {"team/*"}}, nil, 200)
	viewer := testkit.NewClient(t, admin.BaseURL)
	testkit.Login(t, viewer, reader.Username, testkit.UserPassword)
	db := f.openDB(t)
	seedCatalogRow(t, db, "team/app", "latest", "2026-01-01T00:00:00Z", 1, 10, time.Now().UTC())
	type pageView struct {
		Items    []testkit.CatalogItem
		Total    int
		Page     int
		PageSize int `json:"page_size"`
	}
	for _, tc := range []struct {
		query                string
		page, pageSize, rows int
	}{
		{"page=-1&page_size=-1", 0, 50, 1},
		{"page=2oops&page_size=not-a-size", 0, 50, 1},
		{"page=0&page_size=99999", 0, 500, 1},
		{"page=1&page_size=1", 1, 1, 0},
		{fmt.Sprintf("page=%d&page_size=500", math.MaxInt), math.MaxInt, 500, 0},
	} {
		for _, client := range []testkit.Client{admin, viewer} {
			page := testkit.Data[pageView](t, client.Send(t, http.MethodGet, "/api/registry/overview?"+tc.query, nil, nil, 200))
			if page.Items == nil || page.Total != 1 || page.Page != tc.page || page.PageSize != tc.pageSize || len(page.Items) != tc.rows {
				t.Fatalf("pagination %q returned %+v", tc.query, page)
			}
		}
	}
}

func TestRegistryProxyRejectsOversizedUpstreamResponses(t *testing.T) {
	const limit = 16 << 20
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte{'x'}, limit+1))
	}))
	t.Cleanup(upstream.Close)

	_, admin := startAPI(t, upstream.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	resp := admin.Send(t, http.MethodGet, "/api/registry/org/team/app/blobs/sha256:oversized", nil, nil, http.StatusRequestEntityTooLarge)
	assertBusinessError(t, resp, 41300)
}

func TestRegistryArtifactClassificationAndEnvDrivenPublicHost(t *testing.T) {
	const (
		helmRepo    = "charts/redis"
		helmCreated = "2026-12-17T02:30:00Z"
		emptyDigest = "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v2/" + helmRepo + "/tags/list":
			writeJSON(w, map[string]any{
				"name": helmRepo,
				"tags": []string{"19.1.0", "sha256-deadbeef.sig", "19.1.0.sbom"},
			})
		case "/v2/" + helmRepo + "/manifests/19.1.0":
			w.Header().Set("Docker-Content-Digest", digestOne)
			writeJSON(w, map[string]any{
				"schemaVersion": 2,
				"mediaType":     manifestType,
				"annotations":   map[string]string{"org.opencontainers.image.created": helmCreated},
				"config": map[string]any{
					"mediaType": "application/vnd.cncf.helm.config.v1+json",
					"digest":    configDigest,
					"size":      150,
				},
				"layers": []map[string]any{
					{
						"mediaType": "application/vnd.cncf.helm.chart.content.v1.tar+gzip",
						"digest":    digestTwo,
						"size":      4096,
					},
				},
			})
		case "/v2/" + helmRepo + "/blobs/" + configDigest:
			writeJSON(w, map[string]any{"name": "redis", "version": "19.1.0"})
		case "/v2/" + helmRepo + "/manifests/sha256-deadbeef.sig":
			w.Header().Set("Docker-Content-Digest", digestTwo)
			writeJSON(w, map[string]any{
				"schemaVersion": 2,
				"mediaType":     manifestType,
				"config": map[string]any{
					"mediaType": "application/vnd.oci.image.config.v1+json",
					"digest":    configDigest,
					"size":      50,
				},
				"layers": []map[string]any{
					{
						"mediaType": "application/vnd.dev.cosign.simplesigning.v1+json",
						"digest":    digestOne,
						"size":      250,
					},
				},
			})
		case "/v2/" + helmRepo + "/manifests/19.1.0.sbom":
			w.Header().Set("Docker-Content-Digest", emptyDigest)
			writeJSON(w, map[string]any{
				"schemaVersion": 2,
				"mediaType":     manifestType,
				"artifactType":  "application/vnd.cyclonedx+json",
				"config": map[string]any{
					"mediaType": "application/vnd.oci.empty.v1+json",
					"digest":    emptyDigest,
					"size":      2,
				},
				"layers": []map[string]any{
					{
						"mediaType": "application/vnd.cyclonedx+json",
						"digest":    digestOne,
						"size":      900,
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)

	// 1. Configured DOCKERY_PUBLIC_URL → registry_host / registryHost is derived from env.
	f := newFixture(t, upstream.URL)
	f.env = []string{"DOCKERY_PUBLIC_URL=https://registry.acme.example:8443/"}
	stop := f.start(t, testkit.AdminPassword)
	admin := testkit.NewClient(t, "http://"+f.address)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)

	notifications(t, f, admin)(notification("helm-push", "push", helmRepo, manifestType))

	type overviewRow struct {
		Repo         string `json:"repo"`
		LatestTag    string `json:"latest_tag"`
		ArtifactKind string `json:"artifact_kind"`
		ArtifactType string `json:"artifact_type"`
		Created      string `json:"created"`
	}
	type overviewView struct {
		Items        []overviewRow `json:"items"`
		RegistryHost string        `json:"registry_host"`
	}

	testkit.Await(t, 8*time.Second, "helm chart overview row with artifact_kind=helm", func() bool {
		ov := testkit.Data[overviewView](t, admin.Send(t, http.MethodGet, "/api/registry/overview", nil, nil, http.StatusOK))
		return ov.RegistryHost == "registry.acme.example:8443" &&
			len(ov.Items) == 1 &&
			ov.Items[0].Repo == helmRepo &&
			ov.Items[0].LatestTag == "19.1.0" &&
			ov.Items[0].ArtifactKind == "helm" &&
			ov.Items[0].ArtifactType == "application/vnd.cncf.helm.config.v1+json" &&
			ov.Items[0].Created == helmCreated
	})

	// Verify `kind` filter works across both SQL fast-path (admin) and pattern-restricted path (reader).
	reader := testkit.CreateUser(t, admin, "kind-filter-reader", "view")
	admin.Send(t, http.MethodPost, fmt.Sprintf("/api/users/%d/permissions", reader.ID), map[string][]string{"repo_patterns": {"charts/*"}}, nil, http.StatusOK)
	viewer := testkit.NewClient(t, admin.BaseURL)
	testkit.Login(t, viewer, reader.Username, testkit.UserPassword)
	for _, client := range []testkit.Client{admin, viewer} {
		helmMatches := testkit.Data[overviewView](t, client.Send(t, http.MethodGet, "/api/registry/overview?kind=helm", nil, nil, http.StatusOK))
		if len(helmMatches.Items) != 1 || helmMatches.Items[0].Repo != helmRepo {
			t.Fatalf("expected kind=helm to match %s, got %+v", helmRepo, helmMatches)
		}
		imageMatches := testkit.Data[overviewView](t, client.Send(t, http.MethodGet, "/api/registry/overview?kind=image", nil, nil, http.StatusOK))
		if len(imageMatches.Items) != 0 {
			t.Fatalf("expected kind=image to exclude helm chart, got %+v", imageMatches)
		}
	}

	type tagRow struct {
		Tag          string `json:"tag"`
		ArtifactKind string `json:"artifactKind"`
		ArtifactType string `json:"artifactType"`
	}
	type tagDetailsView struct {
		Items        []tagRow `json:"items"`
		RegistryHost string   `json:"registryHost"`
	}
	td := testkit.Data[tagDetailsView](t, admin.Send(t, http.MethodGet, "/api/registry/"+helmRepo+"/tags/details", nil, nil, http.StatusOK))
	if td.RegistryHost != "registry.acme.example:8443" || len(td.Items) != 3 {
		t.Fatalf("unexpected tag details envelope: %+v", td)
	}
	gotKinds := map[string]string{}
	for _, item := range td.Items {
		gotKinds[item.Tag] = item.ArtifactKind
	}
	if gotKinds["19.1.0"] != "helm" || gotKinds["sha256-deadbeef.sig"] != "signature" || gotKinds["19.1.0.sbom"] != "sbom" {
		t.Fatalf("per-tag artifact classification mismatch: %+v", gotKinds)
	}

	// 2. Restart with DOCKERY_PUBLIC_URL unset (even though YAML has token.public_url) → degrades to empty host.
	stop()
	f.env = []string{"DOCKERY_PUBLIC_URL="}
	f.start(t, "")
	admin = testkit.NewClient(t, "http://"+f.address)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)

	ovNoHost := testkit.Data[overviewView](t, admin.Send(t, http.MethodGet, "/api/registry/overview", nil, nil, http.StatusOK))
	if ovNoHost.RegistryHost != "" {
		t.Fatalf("expected empty registry_host when DOCKERY_PUBLIC_URL is unset, got %q", ovNoHost.RegistryHost)
	}
	tdNoHost := testkit.Data[tagDetailsView](t, admin.Send(t, http.MethodGet, "/api/registry/"+helmRepo+"/tags/details", nil, nil, http.StatusOK))
	if tdNoHost.RegistryHost != "" {
		t.Fatalf("expected empty registryHost when DOCKERY_PUBLIC_URL is unset, got %q", tdNoHost.RegistryHost)
	}
}
