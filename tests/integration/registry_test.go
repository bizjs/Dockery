package integration

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dockery-tests/testkit"
)

const repository = "org/team/app"
const manifestType = "application/vnd.oci.image.manifest.v1+json"
const digestOne = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
const digestTwo = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
const configDigest = "sha256:3333333333333333333333333333333333333333333333333333333333333333"

// registryFixture speaks just the upstream Distribution HTTP protocol used by the API.
type registryFixture struct {
	mu           sync.Mutex
	tags         map[string]map[string]string
	deleteDelay  time.Duration
	deleted      bool
	pageSize     int
	blockCatalog bool
	reads        map[string]int
	beforeTags   func(*http.Request)
	tagsFailures map[string]bool
}

func (r *registryFixture) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if r.beforeTags != nil && strings.HasSuffix(req.URL.Path, "/tags/list") {
		r.beforeTags(req)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if req.Header.Get("Authorization") == "" {
		http.Error(w, "missing registry authorization", 401)
		return
	}
	if req.URL.Path == "/v2/_catalog" {
		if r.blockCatalog {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		repos := slices.Sorted(maps.Keys(r.tags))
		if r.pageSize > 0 {
			cursor := req.URL.Query().Get("last")
			for len(repos) > 0 && repos[0] <= cursor {
				repos = repos[1:]
			}
			if len(repos) > r.pageSize {
				repos = repos[:r.pageSize]
				w.Header().Set("Link", fmt.Sprintf(`</v2/_catalog?last=%s>; rel="next"`, url.QueryEscape(repos[len(repos)-1])))
			}
		}
		writeJSON(w, map[string]any{"repositories": repos})
		return
	}
	for name, tags := range r.tags {
		path, ok := strings.CutPrefix(req.URL.Path, "/v2/"+name+"/")
		if !ok {
			continue
		}
		if path == "tags/list" {
			if r.reads != nil {
				r.reads[name]++
			}
			if r.tagsFailures[name] {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if r.deleted {
				time.Sleep(r.deleteDelay)
			}
			writeJSON(w, map[string]any{"name": name, "tags": slices.Sorted(maps.Keys(tags))})
			return
		}
		if path == "blobs/"+configDigest {
			writeJSON(w, map[string]string{"architecture": "amd64", "os": "linux", "created": "2026-01-01T00:00:00Z"})
			return
		}
		ref, ok := strings.CutPrefix(path, "manifests/")
		if !ok {
			break
		}
		switch req.Method {
		case "DELETE":
			for tag, digest := range tags {
				if digest == ref {
					delete(tags, tag)
				}
			}
			r.deleted = true
			w.WriteHeader(202)
			return
		case "GET", "HEAD":
			digest := tags[ref]
			if digest == "" && slices.Contains(slices.Collect(maps.Values(tags)), ref) {
				digest = ref
			}
			if digest == "" {
				break
			}
			w.Header().Set("Docker-Content-Digest", digest)
			w.Header().Set("Content-Type", manifestType)
			if req.Method == "GET" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"schemaVersion": 2, "mediaType": manifestType,
					"config": map[string]any{"digest": configDigest, "size": 100}, "layers": []any{},
				})
			}
			return
		case "PUT":
			_, _ = io.Copy(io.Discard, req.Body)
			w.Header().Set("Docker-Content-Digest", digestOne)
			w.WriteHeader(201)
			return
		}
		break
	}
	http.NotFound(w, req)
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func TestRegistryDistinguishesTagsReferenceFromRepositoryTagList(t *testing.T) {
	const nestedRepo = repository + "/manifests"
	fixture := &registryFixture{tags: map[string]map[string]string{repository: {"tags": digestOne}}}
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v2/"+nestedRepo+"/tags/list" {
			writeJSON(w, map[string]any{"name": nestedRepo, "tags": []string{"release"}})
			return
		}
		fixture.ServeHTTP(w, r)
	}))
	t.Cleanup(registry.Close)
	_, admin := startAPI(t, registry.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)

	t.Run("manifest with a tags reference", func(t *testing.T) {
		for _, name := range []string{repository, url.PathEscape(repository)} {
			resp := admin.Send(t, http.MethodGet, "/api/registry/"+name+"/manifests/tags", nil, nil, 200)
			data := testkit.Data[map[string]any](t, resp)
			if resp.Header.Get("Docker-Content-Digest") != digestOne || data["mediaType"] != manifestType {
				t.Fatalf("GET manifest for %q returned the wrong resource: %s", name, resp.Body)
			}
		}
	})

	t.Run("tag list for a repository ending in manifests", func(t *testing.T) {
		path := "/api/registry/" + url.PathEscape(nestedRepo) + "/tags"
		for _, target := range []string{path, path + "/"} {
			data := testkit.Data[struct {
				Name string
				Tags []string
			}](t, admin.Send(t, http.MethodGet, target, nil, nil, 200))
			if data.Name != nestedRepo || !slices.Equal(data.Tags, []string{"release"}) {
				t.Fatalf("GET %s returned the wrong repository: %+v", target, data)
			}
		}
	})

	t.Run("permission follows the selected repository", func(t *testing.T) {
		reader := testkit.CreateUser(t, admin, "manifest-reader", "view")
		permissions := fmt.Sprintf("/api/users/%d/permissions", reader.ID)
		admin.Send(t, http.MethodPost, permissions, map[string][]string{"repo_patterns": {repository}}, nil, 200)
		viewer := testkit.NewClient(t, admin.BaseURL)
		testkit.Login(t, viewer, reader.Username, testkit.UserPassword)
		viewer.Send(t, http.MethodGet, "/api/registry/"+repository+"/manifests/tags", nil, nil, 200)
		viewer.Send(t, http.MethodGet, "/api/registry/"+url.PathEscape(nestedRepo)+"/tags", nil, nil, 403)
	})
}

func TestRegistryBrowsingWebhookAndDeletion(t *testing.T) {
	registry := httptest.NewServer(&registryFixture{
		deleteDelay: 200 * time.Millisecond,
		tags: map[string]map[string]string{
			repository:     {"1.0.0": digestOne, "2.0.0": digestTwo},
			"shared/tools": {"stable": digestOne},
		},
	})
	t.Cleanup(registry.Close)
	f, admin := startAPI(t, registry.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	reader := testkit.CreateUser(t, admin, "limited-reader", "view")
	admin.Send(t, "POST", "/api/users/"+strconv.Itoa(reader.ID)+"/permissions", map[string][]string{"repo_patterns": {repository}}, nil, 200)
	viewer := testkit.NewClient(t, admin.BaseURL)
	testkit.Login(t, viewer, reader.Username, testkit.UserPassword)

	catalog := testkit.Data[struct{ Repositories []string }](t, viewer.Send(t, "GET", "/api/registry/catalog", nil, nil, 200))
	if !slices.Equal(catalog.Repositories, []string{repository}) {
		t.Fatalf("restricted catalog: %+v", catalog)
	}
	base := "/api/registry/" + repository
	tags := testkit.Data[struct{ Tags []string }](t, viewer.Send(t, "GET", base+"/tags", nil, nil, 200))
	if !slices.Equal(tags.Tags, []string{"1.0.0", "2.0.0"}) {
		t.Fatalf("unexpected tags: %+v", tags)
	}
	type detail struct {
		Tag, Architecture string
		Size              int
	}
	details := testkit.Data[struct{ Items []detail }](t, viewer.Send(t, "GET", base+"/tags/details", nil, nil, 200)).Items
	if len(details) != 2 || !slices.Contains(details, detail{"2.0.0", "amd64", 100}) {
		t.Fatalf("unexpected tag details: %+v", details)
	}
	encoded := "/api/registry/" + url.PathEscape(repository)
	encodedDetails := testkit.Data[struct{ Items []detail }](t, viewer.Send(t, "GET", encoded+"/tags/details", nil, nil, 200)).Items
	if !slices.Equal(encodedDetails, details) {
		t.Fatalf("URL-encoded repository changed the tag details: %+v", encodedDetails)
	}
	manifest := viewer.Send(t, "GET", base+"/manifests/2.0.0", nil, nil, 200)
	if manifest.Header.Get("Docker-Content-Digest") != digestTwo || testkit.Data[map[string]any](t, manifest)["mediaType"] != manifestType {
		t.Fatalf("manifest lost digest or media type: %v %s", manifest.Header, manifest.Body)
	}
	blob := testkit.Data[map[string]string](t, viewer.Send(t, "GET", base+"/blobs/"+configDigest, nil, nil, 200))
	if blob["architecture"] != "amd64" {
		t.Fatalf("unexpected config blob: %v", blob)
	}
	viewer.Send(t, "GET", "/api/registry/shared/tools/tags", nil, nil, 403)
	viewer.Send(t, "DELETE", base+"/manifests/2.0.0", nil, nil, 403)

	secret, err := os.ReadFile(filepath.Join(f.dir, "webhook-secret"))
	if err != nil {
		t.Fatal(err)
	}
	callback := "/api/internal/registry-events"
	headers := http.Header{"Content-Type": {"application/vnd.docker.distribution.events.v1+json"}}
	headers.Set("Authorization", "Bearer "+strings.TrimSpace(string(secret)))
	admin.Send(t, "POST", callback, registryEvent("push-1", "push", repository), headers, 200)
	admin.Send(t, "POST", callback, registryEvent("push-2", "push", "shared/tools"), headers, 200)
	awaitCatalog(t, viewer, 2, "2.0.0", 0)
	testkit.Await(t, 5*time.Second, "unrestricted catalog containing both repos", func() bool {
		return len(testkit.Catalog(t, admin)) == 2
	})
	untrusted := headers.Clone()
	untrusted.Del("Authorization")
	admin.Send(t, "POST", callback, registryEvent("pull-missing-auth", "pull", repository), untrusted, 401)
	untrusted.Set("Authorization", "Bearer invalid-test-secret")
	admin.Send(t, "POST", callback, registryEvent("pull-invalid-auth", "pull", repository), untrusted, 401)
	awaitCatalog(t, viewer, 2, "2.0.0", 0)
	pull := registryEvent("pull-1", "pull", repository)
	admin.Send(t, "POST", callback, pull, headers, 200)
	admin.Send(t, "POST", callback, pull, headers, 200)
	awaitCatalog(t, viewer, 2, "2.0.0", 1)
	admin.Send(t, "DELETE", base+"/manifests/2.0.0", nil, nil, 200)
	if items := testkit.Catalog(t, viewer); !slices.Equal(items, []testkit.CatalogItem{{Repo: repository, Tag: "1.0.0", TagCount: 1, Pulls: 1}}) {
		t.Fatalf("catalog should reflect successful deletion immediately: %+v", items)
	}
	admin.Send(t, "DELETE", base+"/manifests/"+digestOne, nil, nil, 200)
	if items := testkit.Catalog(t, viewer); len(items) != 0 {
		t.Fatalf("deleted repository remained in overview: %+v", items)
	}
}

func TestRegistryPolicyAndManifestPut(t *testing.T) {
	registry := httptest.NewServer(&registryFixture{tags: map[string]map[string]string{
		repository: {"1.0.0": digestOne},
	}})
	t.Cleanup(registry.Close)
	f, admin := startAPI(t, registry.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	const policy = "/api/admin/registry-policy"
	type policyView struct {
		Protect    bool     `json:"prevent_tag_overwrite"`
		Exclusions []string `json:"overwrite_exclusions"`
		Version    int      `json:"version"`
	}
	if got := testkit.Data[policyView](t, admin.Send(t, "GET", policy, nil, nil, 200)); got.Protect || got.Version != 0 || len(got.Exclusions) != 0 {
		t.Fatalf("unexpected default policy: %+v", got)
	}
	admin.Send(t, "PATCH", policy, map[string]any{
		"version": 0, "prevent_tag_overwrite": true, "overwrite_exclusions": []string{"release/*"},
	}, nil, 422)
	update := map[string]any{"version": 0, "prevent_tag_overwrite": true, "overwrite_exclusions": []string{"latest"}}
	got := testkit.Data[policyView](t, admin.Send(t, "PATCH", policy, update, nil, 200))
	if !got.Protect || got.Version != 1 || !slices.Equal(got.Exclusions, []string{"latest"}) {
		t.Fatalf("policy update: %+v", got)
	}
	admin.Send(t, "PATCH", policy, update, nil, 409)
	assertAudit(t, admin, "registry.policy.updated", "tag-overwrite-protection")

	path := "/v2/" + repository + "/manifests/"
	headers := http.Header{"Content-Type": {manifestType}}
	body := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json"}`)
	challenge := admin.Send(t, "PUT", path+"1.0.0", body, headers, 401)
	assertDockerError(t, challenge, "UNAUTHORIZED")
	testkit.RequireContains(t, challenge.Header.Get("WWW-Authenticate"), `realm="http://`+f.address+`/token"`)
	testkit.RequireContains(t, challenge.Header.Get("WWW-Authenticate"), `scope="repository:`+repository+`:pull,push"`)
	credential := token(t, admin, "repository:"+repository+":push", basic("admin", testkit.AdminPassword))
	headers.Set("Authorization", "Bearer "+credential)
	denied := admin.Send(t, "PUT", path+"1.0.0", body, headers, 409)
	assertDockerError(t, denied, "DENIED")
	accepted := admin.Send(t, "PUT", path+"latest", body, headers, 201)
	if accepted.Header.Get("Docker-Content-Digest") != digestOne || len(accepted.Body) != 0 {
		t.Fatalf("expected raw upstream response, got %v %s", accepted.Header, accepted.Body)
	}
	compatible := testkit.Data[policyView](t, admin.Send(t, "PATCH", policy, map[string]any{
		"version": 1, "prevent_tag_overwrite": false,
	}, nil, 200))
	if compatible.Protect || compatible.Version != 2 || !slices.Equal(compatible.Exclusions, []string{"latest"}) {
		t.Fatalf("update without exceptions: %+v", compatible)
	}
	// With protection disabled, only the upstream registry evaluates its credentials.
	headers.Set("Authorization", "Bearer opaque-upstream-credential")
	admin.Send(t, "PUT", path+"1.0.0", body, headers, 201)
}

func TestStartupReconcilesCatalogAndOverviewPaginates(t *testing.T) {
	registry := httptest.NewServer(&registryFixture{tags: map[string]map[string]string{
		repository:     {"1.0.0": digestOne, "2.0.0": digestTwo},
		"shared/tools": {"stable": digestOne},
	}})
	t.Cleanup(registry.Close)
	_, admin := startAPI(t, registry.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	testkit.Await(t, 10*time.Second, "initial reconciliation discovers both repositories without a webhook", func() bool {
		return len(testkit.Catalog(t, admin)) == 2
	})
	testkit.Await(t, 5*time.Second, "audit entries for both reconciled repositories", func() bool {
		type entry struct{ Actor, Action, Target string }
		audit := testkit.Data[struct{ Items []entry }](t, admin.Send(t, "GET", "/api/audit", nil, nil, 200))
		var added []string
		for _, item := range audit.Items {
			if item.Actor == "reconciler" && item.Action == "registry.reconcile.added" {
				added = append(added, item.Target)
			}
		}
		slices.Sort(added)
		return slices.Equal(added, []string{"repository:" + repository, "repository:shared/tools"})
	})
	type overview struct {
		Items []testkit.CatalogItem
		Total int
		Page  int
	}
	path := "/api/registry/overview?sort=tags&direction=desc&page_size=1"
	first := testkit.Data[overview](t, admin.Send(t, "GET", path+"&page=0", nil, nil, 200))
	second := testkit.Data[overview](t, admin.Send(t, "GET", path+"&page=1", nil, nil, 200))
	filtered := testkit.Data[overview](t, admin.Send(t, "GET", path+"&q=TOOLS", nil, nil, 200))
	if first.Total != 2 || first.Page != 0 || len(first.Items) != 1 || first.Items[0].Repo != repository ||
		second.Total != 2 || second.Page != 1 || len(second.Items) != 1 || second.Items[0].Repo != "shared/tools" ||
		filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].Repo != "shared/tools" {
		t.Fatalf("overview pagination, sorting, or search: first=%+v second=%+v filtered=%+v", first, second, filtered)
	}
}

func TestMaintenanceAndAudit(t *testing.T) {
	registry := httptest.NewServer(&registryFixture{tags: make(map[string]map[string]string)})
	t.Cleanup(registry.Close)
	_, admin := startAPI(t, registry.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	result := testkit.Data[struct {
		Success    bool
		OutputTail string `json:"output_tail"`
	}](t, admin.Send(t, "POST", "/api/admin/gc", nil, nil, 200))
	if !result.Success {
		t.Fatalf("garbage collection failed: %+v", result)
	}
	testkit.RequireContains(t, result.OutputTail, "test registry collected")
	assertAudit(t, admin, "gc.completed", "")
	assertBusinessError(t, admin.Send(t, "POST", "/api/admin/rotate-signing-key", nil, nil, 501), 50100)
}

func registryEvent(eventID, action, repo string) map[string]any {
	return map[string]any{"events": []map[string]any{{
		"id": eventID, "action": action,
		"target": map[string]string{"repository": repo, "mediaType": "application/vnd.docker.distribution.manifest.v2+json", "digest": digestOne},
	}}}
}

func awaitCatalog(t *testing.T, c testkit.Client, count int, tag string, pulls int) {
	t.Helper()
	var last []testkit.CatalogItem
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("last catalog while waiting for %s: %+v", tag, last)
		}
	})
	testkit.Await(t, 5*time.Second, "restricted catalog tag and pull counts", func() bool {
		last = testkit.Catalog(t, c)
		return len(last) == 1 && last[0] == (testkit.CatalogItem{Repo: repository, Tag: tag, TagCount: count, Pulls: pulls})
	})
}
