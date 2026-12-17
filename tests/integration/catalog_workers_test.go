package integration

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"dockery-tests/testkit"
)

type distributionEvent struct {
	ID     string            `json:"id,omitempty"`
	Action string            `json:"action"`
	Target map[string]string `json:"target"`
}

func notification(id, action, repo, mediaType string) distributionEvent {
	return distributionEvent{id, action, map[string]string{"repository": repo, "mediaType": mediaType}}
}

func notifications(t *testing.T, f fixture, api testkit.Client) func(...distributionEvent) {
	t.Helper()
	key, err := os.ReadFile(filepath.Join(f.dir, "webhook-secret"))
	if err != nil {
		t.Fatal(err)
	}
	headers := http.Header{
		"Authorization": {"Bearer " + strings.TrimSpace(string(key))},
		"Content-Type":  {"application/vnd.docker.distribution.events.v1+json"},
	}
	return func(events ...distributionEvent) {
		api.Send(t, http.MethodPost, "/api/internal/registry-events", map[string]any{"events": events}, headers, http.StatusOK)
	}
}

func TestRegistryNotificationsUpdateCatalog(t *testing.T) {
	const blobType = "application/vnd.docker.image.rootfs.diff.tar.gzip"
	registry := &registryFixture{
		blockCatalog: true,
		reads:        make(map[string]int),
		tags: map[string]map[string]string{
			repository:     {"1.0.0": digestOne, "2.0.0": digestTwo},
			"shared/tools": {"stable": digestOne},
			"blob/only":    {"never": digestOne},
		},
	}
	upstream := httptest.NewServer(registry)
	t.Cleanup(upstream.Close)
	f, admin := startAPI(t, upstream.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	post := notifications(t, f, admin)
	batch := []distributionEvent{
		notification("push-index", "push", repository, "application/vnd.oci.image.index.v1+json"),
		notification("push-child", "push", repository, manifestType+"; charset=utf-8"),
		notification("blob", "push", "blob/only", blobType),
		notification("empty-repo", "push", "", manifestType),
	}
	post(batch...)
	awaitCatalog(t, admin, 2, "2.0.0", 0)
	post(batch...)
	post(notification("pull-missing", "pull", "shared/tools", manifestType))
	testkit.Await(t, 5*time.Second, "late pull to populate the missing repository", func() bool {
		items := testkit.Catalog(t, admin)
		return len(items) == 2 && items[1].Repo == "shared/tools" && items[1].Pulls == 0
	})
	pull := notification("pull-once", "pull", repository, manifestType)
	post(pull, notification("blob-pull", "pull", repository, blobType))
	post(pull)
	post(notification("", "pull", repository, manifestType))
	post(notification("", "pull", repository, manifestType))
	items := testkit.Catalog(t, admin)
	if len(items) != 2 || items[0].Pulls != 3 {
		t.Fatalf("expected one counted replay and two ID-less pulls: %+v", items)
	}
	registry.mu.Lock()
	reads, blobReads := registry.reads[repository], registry.reads["blob/only"]
	delete(registry.tags[repository], "2.0.0")
	registry.mu.Unlock()
	if reads != 1 || blobReads != 0 {
		t.Fatalf("duplicate or irrelevant notifications reached the registry: manifest=%d blob=%d", reads, blobReads)
	}
	post(notification("delete", "delete", repository, "application/vnd.docker.distribution.manifest.v2+json"))
	testkit.Await(t, 5*time.Second, "real delete webhook refresh", func() bool {
		items := testkit.Catalog(t, admin)
		return len(items) == 2 && items[0] == (testkit.CatalogItem{Repo: repository, Tag: "1.0.0", TagCount: 1, Pulls: 3})
	})
}

func TestWebhookBurstRefreshesEveryRepository(t *testing.T) {
	const count = 2000
	tags := make(map[string]map[string]string, count)
	events := make([]distributionEvent, 0, count)
	for i := range count {
		repo := fmt.Sprintf("burst/image-%04d", i)
		tags[repo] = map[string]string{"latest": digestOne}
		events = append(events, notification(repo, "push", repo, manifestType))
	}
	upstream := httptest.NewServer(&registryFixture{tags: tags, blockCatalog: true})
	t.Cleanup(upstream.Close)
	f, admin := startAPI(t, upstream.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	notifications(t, f, admin)(events...)
	testkit.Await(t, 25*time.Second, "all burst notifications to reach the persisted catalog", func() bool {
		resp := admin.Send(t, http.MethodGet, "/api/registry/overview?page_size=1", nil, nil, http.StatusOK)
		return testkit.Data[struct{ Total int }](t, resp).Total == count
	})
}

func TestQueuedWebhookRefreshesCoalesceWhileRegistryIsBusy(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{})
	registry := &registryFixture{
		blockCatalog: true, reads: make(map[string]int),
		tags: map[string]map[string]string{
			"team/blocked": {"latest": digestOne}, "team/duplicate": {"latest": digestOne}, "team/other": {"latest": digestOne},
		},
		beforeTags: func(req *http.Request) {
			if req.URL.Path == "/v2/team/blocked/tags/list" {
				entered <- struct{}{}
				select {
				case <-release:
				case <-req.Context().Done():
				}
			}
		},
	}
	upstream := httptest.NewServer(registry)
	t.Cleanup(upstream.Close)
	f, admin := startAPI(t, upstream.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	post := notifications(t, f, admin)
	post(notification("block", "push", "team/blocked", manifestType))
	awaitSignal(t, entered, "refresh worker blocked reading the upstream tag list")
	for i := range 5 {
		post(notification(fmt.Sprintf("repeat-%d", i), "push", "team/duplicate", manifestType))
	}
	post(notification("other", "push", "team/other", manifestType))
	close(release)
	testkit.Await(t, 5*time.Second, "all three distinct repositories refreshed", func() bool {
		return len(testkit.Catalog(t, admin)) == 3
	})
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if registry.reads["team/duplicate"] != 1 || registry.reads["team/other"] != 1 {
		t.Fatalf("queued notifications refreshed unexpected repositories or counts: %v", registry.reads)
	}
}

func TestWebhookCanRefreshAfterUpstreamRetriesAreExhausted(t *testing.T) {
	registry := &registryFixture{
		blockCatalog: true, reads: make(map[string]int), tagsFailures: map[string]bool{"team/retry": true},
		tags: map[string]map[string]string{"team/retry": {"latest": digestOne}, "team/other": {"latest": digestOne}},
	}
	upstream := httptest.NewServer(registry)
	t.Cleanup(upstream.Close)
	f, admin := startAPI(t, upstream.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	post := notifications(t, f, admin)
	post(notification("failed", "push", "team/retry", manifestType))
	testkit.Await(t, 5*time.Second, "worker reaches the failing repository", func() bool {
		registry.mu.Lock()
		defer registry.mu.Unlock()
		return registry.reads["team/retry"] > 0
	})
	post(notification("sentinel", "push", "team/other", manifestType))
	testkit.Await(t, 10*time.Second, "worker completes the next repository after exhausting retries", func() bool {
		items := testkit.Catalog(t, admin)
		return len(items) == 1 && items[0].Repo == "team/other"
	})
	registry.mu.Lock()
	reads := registry.reads["team/retry"]
	delete(registry.tagsFailures, "team/retry")
	registry.mu.Unlock()
	if reads != 3 {
		t.Fatalf("expected an initial request and two retries, got %d", reads)
	}
	post(notification("recovered", "push", "team/retry", manifestType))
	testkit.Await(t, 5*time.Second, "new event refreshes the recovered repository", func() bool {
		items := testkit.Catalog(t, admin)
		return len(items) == 2 && items[1].Repo == "team/retry" && items[1].Tag == "latest"
	})
}

func seedCatalogRow(t *testing.T, db *sql.DB, repo, tag, created string, tags int, size int64, refreshed time.Time) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `INSERT INTO repo_meta (repo, latest_tag, tag_count, size, created, artifact_kind, refreshed_at)
		VALUES (?, ?, ?, ?, ?, 'image', ?)`, repo, tag, tags, size, created, refreshed)
	if err != nil {
		t.Fatal(err)
	}
}

func TestReconcileReadsEveryPageAndRepairsExistingCache(t *testing.T) {
	registry := &registryFixture{
		pageSize: 1, blockCatalog: true, reads: make(map[string]int),
		tags: map[string]map[string]string{
			"team/fresh": {"current": digestOne},
			"team/new":   {"latest": digestOne},
			"team/stale": {"v0.0.9": digestOne, "v0.0.10": digestTwo},
		},
	}
	upstream := httptest.NewServer(registry)
	t.Cleanup(upstream.Close)
	f := newFixture(t, upstream.URL)
	stop := f.start(t, testkit.AdminPassword)
	db := f.openDB(t)
	now := time.Now().UTC()
	seedCatalogRow(t, db, "team/fresh", "current", "2026-01-01", 1, 10, now)
	seedCatalogRow(t, db, "team/stale", "v0.0.9", "2026-01-01", 1, 10, now.Add(-25*time.Hour))
	seedCatalogRow(t, db, "team/vanished", "legacy", "2026-01-01", 1, 10, now)
	// Also seed a fresh row with empty artifact_kind (simulating an upgraded DB row)
	// and verify the startup reconciler backfills its artifact classification immediately.
	if _, err := db.ExecContext(t.Context(), `INSERT INTO repo_meta (repo, latest_tag, tag_count, size, created, artifact_kind, refreshed_at)
		VALUES ('team/unclassified', 'latest', 1, 10, '2026-01-01', '', ?)`, now); err != nil {
		t.Fatal(err)
	}
	registry.tags["team/unclassified"] = map[string]string{"latest": digestOne}
	stop()
	registry.mu.Lock()
	registry.blockCatalog = false
	registry.mu.Unlock()
	f.start(t, "")
	admin := testkit.NewClient(t, "http://"+f.address)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	testkit.Await(t, 10*time.Second, "multi-page registry to replace stale catalog data", func() bool {
		items := testkit.Catalog(t, admin)
		registry.mu.Lock()
		backfilled := registry.reads["team/unclassified"]
		registry.mu.Unlock()
		return len(items) == 4 && items[0].Repo == "team/fresh" && items[1].Repo == "team/new" &&
			items[2].Repo == "team/stale" && items[2].Tag == "v0.0.10" && items[2].TagCount == 2 &&
			items[3].Repo == "team/unclassified" && backfilled == 1
	})
	registry.mu.Lock()
	freshReads, staleReads, backfilledReads := registry.reads["team/fresh"], registry.reads["team/stale"], registry.reads["team/unclassified"]
	registry.mu.Unlock()
	if freshReads != 0 || staleReads != 1 || backfilledReads != 1 {
		t.Fatalf("unexpected cache refreshes: fresh=%d stale=%d backfilled=%d", freshReads, staleReads, backfilledReads)
	}
	audit := testkit.Data[struct {
		Items []struct{ Actor, Action, Target string }
	}](t,
		admin.Send(t, http.MethodGet, "/api/audit", nil, nil, http.StatusOK))
	var changes []string
	for _, entry := range audit.Items {
		if entry.Actor == "reconciler" {
			changes = append(changes, entry.Action+" "+entry.Target)
		}
	}
	slices.Sort(changes)
	if !slices.Equal(changes, []string{"registry.reconcile.added repository:team/new", "registry.reconcile.removed repository:team/vanished"}) {
		t.Fatalf("unexpected reconciliation audit: %v", changes)
	}
	// GC finishes its membership reconciliation synchronously. A second pass
	// over the now-aligned catalog must not add another drift audit entry.
	if result := testkit.Data[gcResult](t, admin.Send(t, http.MethodPost, gcPath, nil, nil, 200)); !result.Success {
		t.Fatalf("second reconciliation failed: %+v", result)
	}
	after := testkit.Data[struct{ Items []struct{ Actor string } }](t, admin.Send(t, http.MethodGet, "/api/audit", nil, nil, 200))
	var auditChanges int
	for _, item := range after.Items {
		if item.Actor == "reconciler" {
			auditChanges++
		}
	}
	if auditChanges != 2 {
		t.Fatalf("unchanged catalog should not log more drift events: got %d total", auditChanges)
	}
}

func TestCatalogSelectsRepresentativeTagsFromRegistry(t *testing.T) {
	tags := make(map[string]map[string]string)
	var events []distributionEvent
	want := map[string]string{
		"cases/empty": "", "cases/latest": "latest", "cases/versioned": "v0.0.10", "cases/numbers": "0.0.10",
		"cases/prerelease": "v1.0.0", "cases/lexical": "staging", "cases/mixed": "v1.0.0", "cases/single": "hello", "cases/minor": "v1.10.0",
	}
	for repo, raw := range map[string][]string{
		"cases/empty": {}, "cases/latest": {"v1.0.0", "latest", "v2.0.0"}, "cases/versioned": {"v0.0.9", "v0.0.10"},
		"cases/numbers": {"0.0.9", "0.0.10"}, "cases/prerelease": {"v1.0.0-rc.1", "v1.0.0", "v1.0.0-rc.2"},
		"cases/lexical": {"main", "dev", "staging"}, "cases/mixed": {"main", "v1.0.0", "abandoned-branch"},
		"cases/single": {"hello"}, "cases/minor": {"v1.2.3", "v1.10.0", "v1.2.10"},
	} {
		tags[repo] = make(map[string]string)
		for _, tag := range raw {
			tags[repo][tag] = digestOne
		}
		events = append(events, notification(repo, "push", repo, manifestType))
	}
	upstream := httptest.NewServer(&registryFixture{tags: tags, blockCatalog: true})
	t.Cleanup(upstream.Close)
	f, admin := startAPI(t, upstream.URL)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	notifications(t, f, admin)(events...)
	var result []testkit.CatalogItem
	testkit.Await(t, 5*time.Second, "representative tag catalog", func() bool {
		result = testkit.Catalog(t, admin)
		return len(result) == len(want)-1
	})
	for _, item := range result {
		if got := want[item.Repo]; got == "" || item.Tag != got || item.TagCount != len(tags[item.Repo]) {
			t.Fatalf("unexpected representative image: %+v, want tag %q", item, got)
		}
	}
}

func TestOverviewOrderingMatchesForRestrictedAndUnrestrictedUsers(t *testing.T) {
	f, admin := startAPI(t, noUpstream)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	reader := testkit.CreateUser(t, admin, "sorted-reader", "view")
	admin.Send(t, http.MethodPost, "/api/users/"+strconv.Itoa(reader.ID)+"/permissions", map[string][]string{"repo_patterns": {"team/*"}}, nil, 200)
	viewer := testkit.NewClient(t, admin.BaseURL)
	testkit.Login(t, viewer, reader.Username, testkit.UserPassword)
	db := f.openDB(t)
	now := time.Now().UTC()
	seedCatalogRow(t, db, "team/c", "latest", "2026-01-01T00:00:00Z", 3, 200, now)
	seedCatalogRow(t, db, "team/b", "latest", "2026-01-03T00:00:00Z", 1, 100, now)
	seedCatalogRow(t, db, "team/a", "latest", "2026-01-02T00:00:00Z", 1, 100, now)
	seedCatalogRow(t, db, "hidden/d", "latest", "2026-01-04T00:00:00Z", 1, 100, now)
	for _, tc := range []struct {
		sort, dir string
		want      []string
	}{
		{"name", "asc", []string{"team/a", "team/b", "team/c"}}, {"name", "desc", []string{"team/c", "team/b", "team/a"}},
		{"size", "asc", []string{"team/a", "team/b", "team/c"}}, {"size", "desc", []string{"team/c", "team/a", "team/b"}},
		{"tags", "asc", []string{"team/a", "team/b", "team/c"}}, {"tags", "desc", []string{"team/c", "team/a", "team/b"}},
		{"updated", "asc", []string{"team/c", "team/a", "team/b"}}, {"updated", "desc", []string{"team/b", "team/a", "team/c"}},
	} {
		for _, client := range []testkit.Client{admin, viewer} {
			var names []string
			for page := range 2 {
				path := fmt.Sprintf("/api/registry/overview?q=TEAM&sort=%s&direction=%s&page_size=2&page=%d", tc.sort, tc.dir, page)
				listed := testkit.Data[struct{ Items []testkit.CatalogItem }](t, client.Send(t, http.MethodGet, path, nil, nil, 200))
				for _, row := range listed.Items {
					names = append(names, row.Repo)
				}
			}
			if !slices.Equal(names, tc.want) {
				t.Fatalf("%s %s: got %v, want %v", tc.sort, tc.dir, names, tc.want)
			}
		}
	}
}
