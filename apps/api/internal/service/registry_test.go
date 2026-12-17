package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"api/internal/biz"
	"api/internal/util/registryfetch"
)

type stubProxyIssuer struct{}

func (stubProxyIssuer) IssueRegistryToken(string, []registryfetch.Access) (string, error) {
	return "proxy-tok", nil
}

func TestToOverviewResponseIncludesArtifactAndRegistryHost(t *testing.T) {
	page := &biz.OverviewPage{
		Total: 1,
		Items: []*biz.RepoMeta{
			{
				Repo:         "charts/redis",
				LatestTag:    "19.0.0",
				TagCount:     3,
				Size:         8192,
				Created:      "2026-12-17T01:00:00Z",
				ArtifactKind: registryfetch.ArtifactKindHelm,
				ArtifactType: "application/vnd.cncf.helm.config.v1+json",
			},
		},
	}

	resp := toOverviewResponse(page, 0, 50, "registry.example.com")
	if resp.RegistryHost != "registry.example.com" {
		t.Fatalf("RegistryHost = %q, want registry.example.com", resp.RegistryHost)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("len(Items) = %d, want 1", len(resp.Items))
	}
	if resp.Items[0].ArtifactKind != registryfetch.ArtifactKindHelm {
		t.Errorf("ArtifactKind = %q, want helm", resp.Items[0].ArtifactKind)
	}
	if resp.Items[0].ArtifactType != "application/vnd.cncf.helm.config.v1+json" {
		t.Errorf("ArtifactType = %q", resp.Items[0].ArtifactType)
	}
}

func TestBuildTagDetailClassifiesArtifactAndReadsAnnotationCreated(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/demo/app/manifests/1.0.0.sbom":
			w.Header().Set("Docker-Content-Digest", "sha256:sbomdigest")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"schemaVersion": 2,
				"mediaType":     registryfetch.MediaTypeOCIImageManifest,
				"artifactType":  "application/vnd.cyclonedx+json",
				"annotations": map[string]string{
					registryfetch.AnnotationCreated: "2026-12-17T05:00:00Z",
				},
				"config": map[string]any{
					"mediaType": registryfetch.MediaTypeOCIEmpty,
					"digest":    "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a",
					"size":      2,
				},
				"layers": []map[string]any{
					{
						"mediaType": "application/vnd.cyclonedx+json",
						"digest":    "sha256:layer1",
						"size":      1024,
					},
				},
			})
		default:
			// Notice: blobs/sha256:... should NOT be fetched for oci.empty config!
			t.Errorf("unexpected upstream request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)

	svc := &RegistryService{
		fetcher:    registryfetch.New(stubProxyIssuer{}, upstream.URL),
		upstream:   upstream.URL,
		publicHost: "localhost:5001",
	}

	childSem := make(chan struct{}, 2)
	detail := svc.buildTagDetail(context.Background(), "demo/app", "1.0.0.sbom", childSem)
	if detail.ArtifactKind != registryfetch.ArtifactKindSBOM {
		t.Errorf("ArtifactKind = %q, want %q", detail.ArtifactKind, registryfetch.ArtifactKindSBOM)
	}
	if detail.ArtifactType != "application/vnd.cyclonedx+json" {
		t.Errorf("ArtifactType = %q, want application/vnd.cyclonedx+json", detail.ArtifactType)
	}
	if detail.Created != "2026-12-17T05:00:00Z" {
		t.Errorf("Created = %q, want 2026-12-17T05:00:00Z", detail.Created)
	}
	if detail.Size != 1026 {
		t.Errorf("Size = %d, want 1026", detail.Size)
	}
	if detail.Digest != "sha256:sbomdigest" {
		t.Errorf("Digest = %q, want sha256:sbomdigest", detail.Digest)
	}
}

func TestParseArtifactKindsFilterAndFilterMetaByKinds(t *testing.T) {
	if got := parseArtifactKindsFilter(""); got != nil {
		t.Fatalf("empty filter = %v, want nil", got)
	}
	if got := parseArtifactKindsFilter("all"); got != nil {
		t.Fatalf("all filter = %v, want nil", got)
	}
	if got := parseArtifactKindsFilter("security"); len(got) != 3 {
		t.Fatalf("security filter = %v, want 3 kinds", got)
	}
	if got := parseArtifactKindsFilter("artifact"); len(got) != 2 {
		t.Fatalf("artifact filter = %v, want wasm + artifact", got)
	}
	if got := parseArtifactKindsFilter("wasm"); len(got) != 1 || got[0] != "wasm" {
		t.Fatalf("wasm filter = %v, want [wasm]", got)
	}

	rows := []*biz.RepoMeta{
		{Repo: "app/web", ArtifactKind: ""},
		{Repo: "charts/nginx", ArtifactKind: "helm"},
		{Repo: "sec/sbom", ArtifactKind: "sbom"},
		{Repo: "mod/plugin", ArtifactKind: "wasm"},
	}
	sec := filterMetaByKinds(rows, parseArtifactKindsFilter("security"))
	if len(sec) != 1 || sec[0].Repo != "sec/sbom" {
		t.Fatalf("filterMetaByKinds(security) = %+v", sec)
	}
	art := filterMetaByKinds(rows, parseArtifactKindsFilter("artifact"))
	if len(art) != 1 || art[0].Repo != "mod/plugin" {
		t.Fatalf("filterMetaByKinds(artifact) = %+v", art)
	}
	img := filterMetaByKinds(rows, parseArtifactKindsFilter("image"))
	if len(img) != 1 || img[0].Repo != "app/web" {
		t.Fatalf("filterMetaByKinds(image) = %+v", img)
	}
}
