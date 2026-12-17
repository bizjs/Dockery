package registryfetch

import "strings"

// ClassifyArtifact inspects an OCI/Docker manifest (without extra network
// round-trips) and returns:
//
//   - kind: one of the 7 normalized ArtifactKind* constants
//   - rawType: the effective artifact media type observed on the manifest
//     (empty when none was present and we defaulted to ArtifactKindImage)
//
// Resolution follows OCI Image Spec v1.1 artifact guidance with v1.0
// fallbacks:
//
//  1. Top-level `manifest.artifactType` when set and non-empty.
//  2. For index / manifest-list responses (`IsList()`): if every non-empty
//     child `artifactType` (ignoring BuildKit unknown-platform attestation
//     sidecars when runnable children exist) points to a non-image artifact,
//     classify by the first such child; otherwise treat as `image`.
//  3. `manifest.config.mediaType` when present and not `application/vnd.oci.empty.v1+json`.
//  4. First non-empty `manifest.layers[i].mediaType` (covering empty-config
//     OCI 1.1 artifacts that omit top-level `artifactType`, such as Cosign
//     SimpleSigning `.sig` / `.att` / `.sbom` manifests).
func ClassifyArtifact(m *Manifest) (kind string, rawType string) {
	if m == nil {
		return ArtifactKindImage, ""
	}

	if mt := normalizeMediaType(m.ArtifactType); mt != "" && mt != MediaTypeOCIEmpty {
		return classifyMediaType(mt), mt
	}

	if m.IsList() {
		if childMT := pickIndexArtifactType(m.Manifests); childMT != "" {
			return classifyMediaType(childMT), childMT
		}
		return ArtifactKindImage, normalizeMediaType(m.MediaType)
	}

	if m.Config != nil {
		cfgMT := normalizeMediaType(m.Config.MediaType)
		if cfgMT != "" && cfgMT != MediaTypeOCIEmpty {
			// Cosign v2 SimpleSigning / attestation / SBOM tags often use a
			// standard OCI image config mediaType while carrying the real
			// payload mediaType on layers[0] (e.g. SimpleSigning or DSSE/in-toto).
			if isStandardImageConfig(cfgMT) {
				if layerKind, layerMT := detectSupplyChainLayer(m.Layers); layerKind != "" {
					return layerKind, layerMT
				}
			}
			return classifyMediaType(cfgMT), cfgMT
		}
	}

	for _, l := range m.Layers {
		if lmt := normalizeMediaType(l.MediaType); lmt != "" && lmt != MediaTypeOCIEmpty {
			// When config was explicitly oci.empty, ORAS default file layers
			// (`application/vnd.oci.image.layer.v1.tar` / `.tar+gzip`) represent
			// generic file artifacts rather than runnable container images.
			if m.Config != nil && normalizeMediaType(m.Config.MediaType) == MediaTypeOCIEmpty && isStandardImageLayer(lmt) {
				return ArtifactKindArtifact, lmt
			}
			return classifyMediaType(lmt), lmt
		}
	}

	// Empty config + zero layers with no artifactType: generic OCI artifact
	// if config was explicitly oci.empty, otherwise default to image.
	if m.Config != nil && normalizeMediaType(m.Config.MediaType) == MediaTypeOCIEmpty {
		return ArtifactKindArtifact, MediaTypeOCIEmpty
	}
	return ArtifactKindImage, ""
}

// CreatedAnnotation extracts the standard OCI creation timestamp annotation
// from a manifest when config.created is unavailable (common for Helm charts
// and ORAS artifacts).
func (m *Manifest) CreatedAnnotation() string {
	if m == nil || len(m.Annotations) == 0 {
		return ""
	}
	return strings.TrimSpace(m.Annotations[AnnotationCreated])
}

func pickIndexArtifactType(entries []ManifestListEntry) string {
	hasRunnable := false
	for _, e := range entries {
		if e.Platform.Os != "" && e.Platform.Os != "unknown" {
			hasRunnable = true
			break
		}
	}
	for _, e := range entries {
		if hasRunnable && e.Platform.Os == "unknown" {
			continue
		}
		if mt := normalizeMediaType(e.ArtifactType); mt != "" && mt != MediaTypeOCIEmpty {
			return mt
		}
	}
	return ""
}

func normalizeMediaType(mt string) string {
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = mt[:i]
	}
	return strings.TrimSpace(mt)
}

func isStandardImageConfig(mt string) bool {
	switch mt {
	case "application/vnd.oci.image.config.v1+json",
		"application/vnd.docker.container.image.v1+json",
		"application/vnd.docker.container.image.rootfs.diff+x-gtar":
		return true
	}
	return false
}

func isStandardImageLayer(mt string) bool {
	return strings.HasPrefix(mt, "application/vnd.oci.image.layer.") ||
		strings.HasPrefix(mt, "application/vnd.docker.image.rootfs.")
}

// detectSupplyChainLayer checks whether layers carry an explicit signature,
// attestation, or SBOM payload even when the outer manifest sets an OCI image
// config mediaType (which Cosign does for backwards compatibility with older
// registries).
func detectSupplyChainLayer(layers []Descriptor) (kind string, rawType string) {
	for _, l := range layers {
		mt := normalizeMediaType(l.MediaType)
		if mt == "" {
			continue
		}
		if isStandardImageLayer(mt) {
			return "", ""
		}
		k := classifyMediaType(mt)
		switch k {
		case ArtifactKindSignature, ArtifactKindAttestation, ArtifactKindSBOM, ArtifactKindHelm, ArtifactKindWasm:
			return k, mt
		}
		// Cosign SimpleSigning uses `application/vnd.dev.cosign.simplesigning.v1+json`,
		// already matched above; Cosign SBOM attachments sometimes use `text/spdx`
		// or `application/spdx+json` on layer[0], also matched above.
	}
	return "", ""
}

func classifyMediaType(mt string) string {
	lower := strings.ToLower(mt)

	// 1. Standard container image configs / indices / manifests.
	if isStandardImageConfig(lower) ||
		isStandardImageLayer(lower) ||
		lower == MediaTypeOCIImageManifest ||
		lower == MediaTypeOCIImageIndex ||
		lower == MediaTypeDockerManifestV2 ||
		lower == MediaTypeDockerManifestList ||
		lower == MediaTypeDockerManifestV1 ||
		lower == MediaTypeDockerManifestV1Signed {
		return ArtifactKindImage
	}

	// 2. Helm Chart.
	if strings.HasPrefix(lower, "application/vnd.cncf.helm.") {
		return ArtifactKindHelm
	}

	// 3. Attestation (checked before generic cosign prefix so
	// `application/vnd.dev.cosign.attestation.*` lands in attestation, not signature).
	if strings.Contains(lower, "in-toto") ||
		strings.HasPrefix(lower, "application/vnd.dev.cosign.attestation.") ||
		strings.HasPrefix(lower, "application/vnd.dsse.envelope.") ||
		strings.Contains(lower, ".attestation") {
		return ArtifactKindAttestation
	}

	// 4. SBOM (SPDX / CycloneDX / Syft).
	if strings.Contains(lower, "spdx") ||
		strings.Contains(lower, "cyclonedx") ||
		strings.Contains(lower, "syft") ||
		strings.Contains(lower, ".sbom") {
		return ArtifactKindSBOM
	}

	// 5. Digital Signatures (Cosign / Notation / Notary).
	if strings.HasPrefix(lower, "application/vnd.dev.cosign.") ||
		strings.HasPrefix(lower, "application/vnd.cncf.notary.") ||
		strings.Contains(lower, "simplesigning") ||
		strings.Contains(lower, "cose+sign") ||
		strings.Contains(lower, "jws+json") {
		return ArtifactKindSignature
	}

	// 6. WebAssembly modules & components.
	if strings.HasPrefix(lower, "application/vnd.wasm.") ||
		strings.HasPrefix(lower, "application/vnd.bytecodealliance.") ||
		lower == "application/wasm" {
		return ArtifactKindWasm
	}

	// 7. Everything else (ORAS files, OPA bundles, Terraform modules, ML weights, etc.).
	return ArtifactKindArtifact
}
