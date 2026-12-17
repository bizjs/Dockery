/**
 * Pure artifact classification & CLI pull-command helpers:
 *   - Maps the 7 normalized backend `ArtifactKind`s onto 4 compact list icon
 *     groups (`image` / `helm` / `security` / `artifact`).
 *   - Generates full, artifact-aware pull commands driven strictly by the
 *     backend's `DOCKERY_PUBLIC_URL` host (degrading cleanly to hostless
 *     references when unset).
 */

import semverValid from 'semver/functions/valid';
import type { ArtifactKind } from '@/services/registry.service';

export type ArtifactIconGroup = 'image' | 'helm' | 'security' | 'artifact';

const KNOWN_KINDS = new Set<ArtifactKind>([
  'image',
  'helm',
  'signature',
  'attestation',
  'sbom',
  'wasm',
  'artifact',
]);

export function normalizeArtifactKind(kind?: string | null): ArtifactKind {
  if (kind && KNOWN_KINDS.has(kind as ArtifactKind)) {
    return kind as ArtifactKind;
  }
  return 'image';
}

/** Maps 7 fine-grained artifact kinds onto the 4 list-level icon families. */
export function getArtifactIconGroup(kind?: string | null): ArtifactIconGroup {
  switch (normalizeArtifactKind(kind)) {
    case 'image':
      return 'image';
    case 'helm':
      return 'helm';
    case 'signature':
    case 'attestation':
    case 'sbom':
      return 'security';
    case 'wasm':
    case 'artifact':
      return 'artifact';
  }
}

/**
 * Formats `<host>/<repo>` when `registryHost` (from `DOCKERY_PUBLIC_URL`) is
 * configured, or degrades to `<repo>` when empty.
 */
export function formatQualifiedRepo(repo: string, registryHost?: string): string {
  const host = registryHost?.trim().replace(/\/+$/, '');
  return host ? `${host}/${repo}` : repo;
}

/**
 * Formats `<host>/<repo>:<tag>` (or `<repo>:<tag>` without host) for quick
 * reference copying in the Catalog table.
 */
export function formatArtifactReference(
  repo: string,
  tag: string,
  registryHost?: string,
): string {
  return `${formatQualifiedRepo(repo, registryHost)}:${tag}`;
}

/**
 * Builds the full CLI pull command for the tag detail drawer according to the
 * 7-way artifact kind and optional `registryHost`.
 */
export function formatPullCommand(opts: {
  repo: string;
  tag: string;
  kind?: string | null;
  registryHost?: string;
}): string {
  const kind = normalizeArtifactKind(opts.kind);
  const qualifiedRepo = formatQualifiedRepo(opts.repo, opts.registryHost);

  if (kind === 'helm') {
    // Standard `helm push` OCI chart tags are canonical SemVer without a
    // leading `v` (and without `+` build metadata). Non-standard tags such as
    // `v1.2.0` or `canary` safely fall back to `oras pull` so the copied
    // command always resolves the exact OCI tag.
    if (!opts.tag.startsWith('v') && !opts.tag.startsWith('V') && semverValid(opts.tag)) {
      return `helm pull oci://${qualifiedRepo} --version ${opts.tag}`;
    }
    return `oras pull ${qualifiedRepo}:${opts.tag}`;
  }

  if (kind === 'image') {
    return `docker pull ${qualifiedRepo}:${opts.tag}`;
  }

  // signature, attestation, sbom, wasm, artifact → universal OCI artifact pull
  return `oras pull ${qualifiedRepo}:${opts.tag}`;
}
