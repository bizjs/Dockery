package registryfetch

import "testing"

func TestClassifyArtifact(t *testing.T) {
	cases := []struct {
		name     string
		manifest *Manifest
		wantKind string
		wantType string
	}{
		{
			name:     "nil manifest defaults to image",
			manifest: nil,
			wantKind: ArtifactKindImage,
			wantType: "",
		},
		{
			name: "standard OCI container image",
			manifest: &Manifest{
				MediaType: MediaTypeOCIImageManifest,
				Config:    &Descriptor{MediaType: "application/vnd.oci.image.config.v1+json"},
				Layers:    []Descriptor{{MediaType: "application/vnd.oci.image.layer.v1.tar+gzip"}},
			},
			wantKind: ArtifactKindImage,
			wantType: "application/vnd.oci.image.config.v1+json",
		},
		{
			name: "standard Docker v2 container image",
			manifest: &Manifest{
				MediaType: MediaTypeDockerManifestV2,
				Config:    &Descriptor{MediaType: "application/vnd.docker.container.image.v1+json"},
				Layers:    []Descriptor{{MediaType: "application/vnd.docker.image.rootfs.diff.tar.gzip"}},
			},
			wantKind: ArtifactKindImage,
			wantType: "application/vnd.docker.container.image.v1+json",
		},
		{
			name: "multi-arch OCI image index with BuildKit attestation sidecar",
			manifest: &Manifest{
				MediaType: MediaTypeOCIImageIndex,
				Manifests: []ManifestListEntry{
					{
						MediaType: MediaTypeOCIImageManifest,
						Platform:  Platform{Os: "linux", Architecture: "amd64"},
					},
					{
						MediaType:    MediaTypeOCIImageManifest,
						ArtifactType: "application/vnd.docker.attestation.manifest.v1+json",
						Platform:     Platform{Os: "unknown", Architecture: "unknown"},
					},
				},
			},
			wantKind: ArtifactKindImage,
			wantType: MediaTypeOCIImageIndex,
		},
		{
			name: "helm chart via config mediaType (helm push OCI v1.0)",
			manifest: &Manifest{
				MediaType: MediaTypeOCIImageManifest,
				Config:    &Descriptor{MediaType: "application/vnd.cncf.helm.config.v1+json"},
				Layers:    []Descriptor{{MediaType: "application/vnd.cncf.helm.chart.content.v1.tar+gzip"}},
			},
			wantKind: ArtifactKindHelm,
			wantType: "application/vnd.cncf.helm.config.v1+json",
		},
		{
			name: "OCI 1.1 explicit artifactType overrides empty config",
			manifest: &Manifest{
				MediaType:    MediaTypeOCIImageManifest,
				ArtifactType: "application/vnd.example.custom.v1+tar",
				Config:       &Descriptor{MediaType: MediaTypeOCIEmpty},
				Layers:       []Descriptor{{MediaType: "application/octet-stream"}},
			},
			wantKind: ArtifactKindArtifact,
			wantType: "application/vnd.example.custom.v1+tar",
		},
		{
			name: "cosign signature with OCI image config compatibility shim",
			manifest: &Manifest{
				MediaType: MediaTypeOCIImageManifest,
				Config:    &Descriptor{MediaType: "application/vnd.oci.image.config.v1+json"},
				Layers:    []Descriptor{{MediaType: "application/vnd.dev.cosign.simplesigning.v1+json"}},
			},
			wantKind: ArtifactKindSignature,
			wantType: "application/vnd.dev.cosign.simplesigning.v1+json",
		},
		{
			name: "notation signature via OCI 1.1 artifactType",
			manifest: &Manifest{
				MediaType:    MediaTypeOCIImageManifest,
				ArtifactType: "application/vnd.cncf.notary.signature",
				Config:       &Descriptor{MediaType: MediaTypeOCIEmpty},
				Layers:       []Descriptor{{MediaType: "application/cose"}},
			},
			wantKind: ArtifactKindSignature,
			wantType: "application/vnd.cncf.notary.signature",
		},
		{
			name: "cosign attestation DSSE / in-toto",
			manifest: &Manifest{
				MediaType: MediaTypeOCIImageManifest,
				Config:    &Descriptor{MediaType: "application/vnd.oci.image.config.v1+json"},
				Layers:    []Descriptor{{MediaType: "application/vnd.dsse.envelope.v1+json"}},
			},
			wantKind: ArtifactKindAttestation,
			wantType: "application/vnd.dsse.envelope.v1+json",
		},
		{
			name: "in-toto attestation via artifactType",
			manifest: &Manifest{
				MediaType:    MediaTypeOCIImageManifest,
				ArtifactType: "application/vnd.in-toto+json",
				Config:       &Descriptor{MediaType: MediaTypeOCIEmpty},
			},
			wantKind: ArtifactKindAttestation,
			wantType: "application/vnd.in-toto+json",
		},
		{
			name: "SPDX SBOM via empty config and layer mediaType",
			manifest: &Manifest{
				MediaType: MediaTypeOCIImageManifest,
				Config:    &Descriptor{MediaType: MediaTypeOCIEmpty},
				Layers:    []Descriptor{{MediaType: "text/spdx+json; charset=utf-8"}},
			},
			wantKind: ArtifactKindSBOM,
			wantType: "text/spdx+json",
		},
		{
			name: "CycloneDX SBOM via artifactType",
			manifest: &Manifest{
				MediaType:    MediaTypeOCIImageManifest,
				ArtifactType: "application/vnd.cyclonedx+json",
				Config:       &Descriptor{MediaType: MediaTypeOCIEmpty},
			},
			wantKind: ArtifactKindSBOM,
			wantType: "application/vnd.cyclonedx+json",
		},
		{
			name: "WebAssembly module via config mediaType",
			manifest: &Manifest{
				MediaType: MediaTypeOCIImageManifest,
				Config:    &Descriptor{MediaType: "application/vnd.wasm.config.v1+json"},
				Layers:    []Descriptor{{MediaType: "application/vnd.wasm.content.layer.v1+wasm"}},
			},
			wantKind: ArtifactKindWasm,
			wantType: "application/vnd.wasm.config.v1+json",
		},
		{
			name: "ORAS file push with oci.empty config and default oci layer tar",
			manifest: &Manifest{
				MediaType: MediaTypeOCIImageManifest,
				Config:    &Descriptor{MediaType: MediaTypeOCIEmpty},
				Layers:    []Descriptor{{MediaType: "application/vnd.oci.image.layer.v1.tar"}},
			},
			wantKind: ArtifactKindArtifact,
			wantType: "application/vnd.oci.image.layer.v1.tar",
		},
		{
			name: "ORAS generic file push with empty config and tar+gzip custom mediaType",
			manifest: &Manifest{
				MediaType: MediaTypeOCIImageManifest,
				Config:    &Descriptor{MediaType: MediaTypeOCIEmpty},
				Layers:    []Descriptor{{MediaType: "application/tar+gzip"}},
			},
			wantKind: ArtifactKindArtifact,
			wantType: "application/tar+gzip",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotKind, gotType := ClassifyArtifact(tc.manifest)
			if gotKind != tc.wantKind || gotType != tc.wantType {
				t.Errorf("ClassifyArtifact() = (%q, %q), want (%q, %q)",
					gotKind, gotType, tc.wantKind, tc.wantType)
			}
		})
	}
}

func TestManifestCreatedAnnotation(t *testing.T) {
	var nilManifest *Manifest
	if got := nilManifest.CreatedAnnotation(); got != "" {
		t.Fatalf("nil manifest CreatedAnnotation = %q, want empty", got)
	}
	m := &Manifest{
		Annotations: map[string]string{
			AnnotationCreated: " 2026-12-17T04:00:00Z ",
		},
	}
	if got := m.CreatedAnnotation(); got != "2026-12-17T04:00:00Z" {
		t.Fatalf("CreatedAnnotation = %q, want 2026-12-17T04:00:00Z", got)
	}
}
