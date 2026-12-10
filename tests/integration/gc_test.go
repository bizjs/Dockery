package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"dockery-tests/testkit"
)

const gcPath = "/api/admin/gc"

type gcResult struct {
	Success    bool
	Error      string
	OutputTail string `json:"output_tail"`
}

func installGCScripts(t *testing.T, f fixture) {
	t.Helper()
	writeFile(t, filepath.Join(f.dir, "supervisorctl"), `#!/bin/sh
printf '%s %s\n' "$3" "$4" >> gc-order
if [ "$3" = stop ] && [ -f stop-fails ]; then
  echo 'test supervisor could not stop registry' >&2
  exit 1
fi
if [ "$3" = start ] && [ -f start-fails ]; then
  echo 'test supervisor could not restart registry' >&2
  exit 1
fi
`, 0700)
	writeFile(t, filepath.Join(f.dir, "registry"), `#!/bin/sh
printf '%s\n' "$*" >> gc-order
if [ -f hold-gc ]; then
  : > gc-entered
  while [ ! -f release-gc ]; do sleep 0.02; done
fi
echo 'test registry collected'
if [ -f collect-fails ]; then exit 1; fi
`, 0700)
}

func gcCommandOrder(t *testing.T, f fixture) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.dir, "gc-order"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func TestGCBlocksConcurrentMaintenanceAndResyncsCatalog(t *testing.T) {
	registry := &registryFixture{tags: map[string]map[string]string{
		"team/empty": {"legacy": digestOne},
		"team/kept":  {"latest": digestOne, "1.0.0": digestTwo},
	}}
	upstream := httptest.NewServer(registry)
	t.Cleanup(upstream.Close)
	f := newFixture(t, upstream.URL)
	installGCScripts(t, f)
	writeFile(t, filepath.Join(f.dir, "hold-gc"), "", 0600)
	release := filepath.Join(f.dir, "release-gc")
	defer func() { _ = os.WriteFile(release, nil, 0600) }()
	f.start(t, testkit.AdminPassword)
	admin := testkit.NewClient(t, "http://"+f.address)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	post := notifications(t, f, admin)
	post(notification("push-empty", "push", "team/empty", manifestType), notification("push-kept", "push", "team/kept", manifestType))
	testkit.Await(t, 5*time.Second, "both repositories appear before GC", func() bool {
		items := testkit.Catalog(t, admin)
		return len(items) == 2 && items[1].TagCount == 2
	})
	root := filepath.Join(f.dir, "registry-data", "docker", "registry", "v2", "repositories")
	empty := filepath.Join(root, "orphan", "nested", "empty", "_manifests", "tags")
	kept := filepath.Join(root, "team", "kept", "_manifests", "tags", "latest")
	for _, path := range []string{empty, kept} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	_, gc := startRequest(t, admin, http.MethodPost, gcPath, nil, nil)
	testkit.Await(t, 5*time.Second, "GC blocked in the registry subprocess", func() bool {
		_, err := os.Stat(filepath.Join(f.dir, "gc-entered"))
		return err == nil
	})
	assertBusinessError(t, admin.Send(t, http.MethodPost, gcPath, nil, nil, http.StatusConflict), 40901)
	admin.Send(t, http.MethodDelete, "/api/registry/team/kept/manifests/latest", nil, nil, http.StatusServiceUnavailable)
	registry.mu.Lock()
	delete(registry.tags, "team/empty")
	delete(registry.tags["team/kept"], "1.0.0")
	registry.mu.Unlock()
	writeFile(t, release, "", 0600)
	result := testkit.Data[gcResult](t, assertAsyncResult(t, gc, http.StatusOK))
	if !result.Success {
		t.Fatalf("GC failed: %+v", result)
	}
	testkit.RequireContains(t, result.OutputTail, "pruned 1 empty repository")
	if calls := gcCommandOrder(t, f); !slices.Equal(calls, []string{"stop registry", "garbage-collect --delete-untagged /etc/docker/registry/config.yml", "start registry"}) {
		t.Fatalf("unexpected GC command sequence: %v", calls)
	}
	if _, err := os.Stat(filepath.Join(root, "orphan")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty repository namespace remains: %v", err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Fatalf("tagged repository was pruned: %v", err)
	}
	testkit.Await(t, 5*time.Second, "GC removed vanished cache rows and refreshed retained repositories", func() bool {
		items := testkit.Catalog(t, admin)
		return len(items) == 1 && items[0].Repo == "team/kept" && items[0].TagCount == 1
	})
	assertAudit(t, admin, "gc.started", "")
	assertAudit(t, admin, "gc.completed", "")
	assertAudit(t, admin, "registry.cache.resynced", "")
	admin.Send(t, http.MethodDelete, "/api/registry/team/kept/manifests/latest", nil, nil, http.StatusOK)
}

func TestGCFailuresFollowRecoverySequence(t *testing.T) {
	fullCycle := []string{"stop registry", "garbage-collect --delete-untagged /etc/docker/registry/config.yml", "start registry"}
	for _, tc := range []struct {
		name    string
		markers []string
		message string
		calls   []string
	}{
		{"stop fails", []string{"stop-fails"}, "test supervisor could not stop registry", []string{"stop registry"}},
		{"collection fails", []string{"collect-fails"}, "garbage-collect", fullCycle},
		{"restart fails", []string{"start-fails"}, "restart registry", fullCycle},
		{"collection and restart fail", []string{"collect-fails", "start-fails"}, "AND restart failed", fullCycle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, noUpstream)
			installGCScripts(t, f)
			for _, marker := range tc.markers {
				writeFile(t, filepath.Join(f.dir, marker), "", 0600)
			}
			f.start(t, testkit.AdminPassword)
			admin := testkit.NewClient(t, "http://"+f.address)
			testkit.Login(t, admin, "admin", testkit.AdminPassword)
			result := testkit.Data[gcResult](t, admin.Send(t, http.MethodPost, gcPath, nil, nil, http.StatusOK))
			if result.Success {
				t.Fatalf("unexpected GC success: %+v", result)
			}
			testkit.RequireContains(t, result.Error, tc.message)
			if calls := gcCommandOrder(t, f); !slices.Equal(calls, tc.calls) {
				t.Fatalf("GC command sequence after failure: got %v, want %v", calls, tc.calls)
			}
			audit := testkit.Data[struct {
				Items []struct {
					Actor, Action string
					Success       bool
				}
			}](t, admin.Send(t, http.MethodGet, "/api/audit", nil, nil, http.StatusOK))
			if !slices.ContainsFunc(audit.Items, func(entry struct {
				Actor, Action string
				Success       bool
			}) bool {
				return entry.Actor == "admin" && entry.Action == "gc.completed" && !entry.Success
			}) {
				t.Fatalf("failed GC did not leave a failure audit entry: %+v", audit)
			}
		})
	}
}

func TestGarbageCollectionCanSkipUntaggedDeletionAndFilesystemPruning(t *testing.T) {
	f := newFixture(t, noUpstream)
	installGCScripts(t, f)
	updateFixtureConfig(t, f, "    timeout_seconds: 10", "    timeout_seconds: 10\n    delete_untagged: false\n    prune_empty_repos: false")
	empty := filepath.Join(f.dir, "registry-data", "docker", "registry", "v2", "repositories", "empty", "_manifests", "tags")
	if err := os.MkdirAll(empty, 0700); err != nil {
		t.Fatal(err)
	}
	f.start(t, testkit.AdminPassword)
	admin := testkit.NewClient(t, "http://"+f.address)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	if result := testkit.Data[gcResult](t, admin.Send(t, http.MethodPost, gcPath, nil, nil, 200)); !result.Success {
		t.Fatalf("GC failed with both cleanup options disabled: %+v", result)
	}
	if calls := gcCommandOrder(t, f); !slices.Equal(calls, []string{"stop registry", "garbage-collect /etc/docker/registry/config.yml", "start registry"}) {
		t.Fatalf("incorrect GC command sequence: %v", calls)
	}
	if _, err := os.Stat(empty); err != nil {
		t.Fatalf("empty repository must remain when pruning is disabled: %v", err)
	}
}

func TestGarbageCollectionPruningPreservesUntaggedManifestRevisions(t *testing.T) {
	f := newFixture(t, noUpstream)
	installGCScripts(t, f)
	updateFixtureConfig(t, f, "    timeout_seconds: 10", "    timeout_seconds: 10\n    delete_untagged: false\n    prune_empty_repos: true")
	reposRoot := filepath.Join(f.dir, "registry-data", "docker", "registry", "v2", "repositories")
	untaggedRevision := filepath.Join(reposRoot, "team", "digest-only", "_manifests", "revisions", "sha256", strings.TrimPrefix(digestOne, "sha256:"), "link")
	sweptEmptyAlgo := filepath.Join(reposRoot, "team", "swept-empty", "_manifests", "revisions", "sha256")
	sweptEmptyTags := filepath.Join(reposRoot, "team", "swept-empty", "_manifests", "tags")
	if err := os.MkdirAll(filepath.Dir(untaggedRevision), 0700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, untaggedRevision, digestOne, 0600)
	for _, dir := range []string{sweptEmptyAlgo, sweptEmptyTags} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}

	f.start(t, testkit.AdminPassword)
	admin := testkit.NewClient(t, "http://"+f.address)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	result := testkit.Data[gcResult](t, admin.Send(t, http.MethodPost, gcPath, nil, nil, http.StatusOK))
	if !result.Success {
		t.Fatalf("GC failed: %+v", result)
	}
	testkit.RequireContains(t, result.OutputTail, "pruned 1 empty repository")
	testkit.RequireContains(t, result.OutputTail, "team/swept-empty")
	if _, err := os.Stat(untaggedRevision); err != nil {
		t.Fatalf("repository with untagged manifest revision was pruned: %v", err)
	}
	if _, err := os.Stat(filepath.Join(reposRoot, "team", "swept-empty")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("repository with neither tags nor revisions was not pruned: %v", err)
	}
}

func TestGarbageCollectionCompletesAfterCallerDisconnects(t *testing.T) {
	f := newFixture(t, noUpstream)
	installGCScripts(t, f)
	writeFile(t, filepath.Join(f.dir, "hold-gc"), "", 0600)
	release := filepath.Join(f.dir, "release-gc")
	defer func() { _ = os.WriteFile(release, nil, 0600) }()
	f.start(t, testkit.AdminPassword)
	admin := testkit.NewClient(t, "http://"+f.address)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, admin.BaseURL+gcPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	completed := make(chan error, 1)
	go func() {
		resp, err := admin.HTTP.Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		completed <- err
	}()
	testkit.Await(t, 5*time.Second, "garbage collection enters the registry process", func() bool {
		_, err := os.Stat(filepath.Join(f.dir, "gc-entered"))
		return err == nil
	})
	cancel()
	if err := awaitSignal(t, completed, "HTTP cancellation"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled GC request, got %v", err)
	}
	writeFile(t, release, "", 0600)
	testkit.Await(t, 5*time.Second, "the detached GC operation restarts Registry", func() bool {
		raw, _ := os.ReadFile(filepath.Join(f.dir, "gc-order"))
		return strings.HasSuffix(string(raw), "start registry\n")
	})
}
