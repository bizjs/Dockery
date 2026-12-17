package biz

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"api/internal/util/registryfetch"
)

type stubTokenIssuer struct{}

func (stubTokenIssuer) IssueRegistryToken(string, []registryfetch.Access) (string, error) {
	return "tok", nil
}

type memRepoMetaRepo struct {
	saved map[string]*RepoMeta
}

func (m *memRepoMetaRepo) Upsert(_ context.Context, meta *RepoMeta) error {
	if m.saved == nil {
		m.saved = make(map[string]*RepoMeta)
	}
	cp := *meta
	m.saved[meta.Repo] = &cp
	return nil
}
func (m *memRepoMetaRepo) Get(_ context.Context, repo string) (*RepoMeta, error) {
	if v, ok := m.saved[repo]; ok {
		return v, nil
	}
	return nil, ErrRepoMetaNotFound
}
func (m *memRepoMetaRepo) Delete(_ context.Context, repo string) error {
	delete(m.saved, repo)
	return nil
}
func (m *memRepoMetaRepo) List(context.Context) ([]*RepoMeta, error)              { return nil, nil }
func (m *memRepoMetaRepo) AllRepos(context.Context) ([]string, error)             { return nil, nil }
func (m *memRepoMetaRepo) ListStale(context.Context, time.Time) ([]string, error) { return nil, nil }
func (m *memRepoMetaRepo) QueryPage(context.Context, OverviewFilter) (*OverviewPage, error) {
	return nil, nil
}
func (m *memRepoMetaRepo) IncrementPull(context.Context, string, time.Time) (int, error) {
	return 0, nil
}

func TestEnqueueRefreshIgnoresEmptyRepository(t *testing.T) {
	u := NewRepoMetaUsecase(nil, nil, slog.Default())
	u.Close()
	u.EnqueueRefresh("")

	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.pending) != 0 {
		t.Fatalf("empty repository was enqueued: %v", u.pending)
	}
}

func TestClose_Idempotent(t *testing.T) {
	u := NewRepoMetaUsecase(nil, nil, slog.Default())
	u.Close()
	u.Close()
}

func TestPickRepresentativeTag(t *testing.T) {
	cases := []struct {
		name string
		tags []string
		want string
	}{
		{"empty", nil, ""},
		{"prefers latest over semver", []string{"v2.0.0", "latest", "v1.0.0"}, "latest"},
		{"highest semver", []string{"0.1.9", "0.1.10", "0.1.2"}, "0.1.10"},
		{
			"skips cosign accessory tags when primary tag exists",
			[]string{"main", "sha256-deadbeef.sig", "sha256-deadbeef.att", "sha256-deadbeef.sbom"},
			"main",
		},
		{
			"falls back to accessory tag when repo has only accessory tags",
			[]string{"sha256-aaa.att", "sha256-bbb.sig"},
			"sha256-bbb.sig",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pickRepresentativeTag(tc.tags); got != tc.want {
				t.Errorf("pickRepresentativeTag(%v) = %q, want %q", tc.tags, got, tc.want)
			}
		})
	}
}

func TestRefreshOnePopulatesHelmArtifactAndAnnotationCreated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/charts/nginx/tags/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "charts/nginx",
				"tags": []string{"1.2.0", "sha256-abc.sig"},
			})
		case "/v2/charts/nginx/manifests/1.2.0":
			w.Header().Set("Docker-Content-Digest", "sha256:1111")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"schemaVersion": 2,
				"mediaType":     registryfetch.MediaTypeOCIImageManifest,
				"annotations": map[string]string{
					registryfetch.AnnotationCreated: "2026-12-17T03:00:00Z",
				},
				"config": map[string]any{
					"mediaType": "application/vnd.cncf.helm.config.v1+json",
					"digest":    "sha256:cfg",
					"size":      120,
				},
				"layers": []map[string]any{
					{
						"mediaType": "application/vnd.cncf.helm.chart.content.v1.tar+gzip",
						"digest":    "sha256:layer",
						"size":      4096,
					},
				},
			})
		case "/v2/charts/nginx/blobs/sha256:cfg":
			// Helm Chart.yaml JSON has no `created`/`os`/`architecture`.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":       "nginx",
				"version":    "1.2.0",
				"appVersion": "1.27.0",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	store := &memRepoMetaRepo{}
	client := registryfetch.New(stubTokenIssuer{}, srv.URL)
	u := NewRepoMetaUsecase(store, client, slog.Default())
	t.Cleanup(u.Close)

	if err := u.RefreshOne(context.Background(), "charts/nginx"); err != nil {
		t.Fatalf("RefreshOne error: %v", err)
	}
	got := store.saved["charts/nginx"]
	if got == nil {
		t.Fatal("expected charts/nginx to be saved")
	}
	if got.LatestTag != "1.2.0" {
		t.Errorf("LatestTag = %q, want 1.2.0", got.LatestTag)
	}
	if got.ArtifactKind != registryfetch.ArtifactKindHelm {
		t.Errorf("ArtifactKind = %q, want %q", got.ArtifactKind, registryfetch.ArtifactKindHelm)
	}
	if got.ArtifactType != "application/vnd.cncf.helm.config.v1+json" {
		t.Errorf("ArtifactType = %q, want helm config mediaType", got.ArtifactType)
	}
	if got.Created != "2026-12-17T03:00:00Z" {
		t.Errorf("Created = %q, want annotation fallback 2026-12-17T03:00:00Z", got.Created)
	}
	if got.Size != 120+4096 {
		t.Errorf("Size = %d, want %d", got.Size, 120+4096)
	}
}
