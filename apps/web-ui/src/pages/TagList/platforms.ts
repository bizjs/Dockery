import type { PlatformEntry } from '@/services/registry.service';

/** `linux/amd64`, `linux/arm/v7`, or `unknown` when everything is empty. */
export function formatPlatform(p: Pick<PlatformEntry, 'os' | 'architecture' | 'variant'>): string {
  const parts: string[] = [];
  if (p.os) parts.push(p.os);
  if (p.architecture) parts.push(p.architecture);
  if (p.variant) parts.push(p.variant);
  return parts.length > 0 ? parts.join('/') : 'unknown';
}

/**
 * Compact label for the Architecture cell of a multi-arch tag:
 *   1 platform  → `linux/amd64`
 *   2 platforms → `linux/amd64, linux/arm64`
 *   3+          → `linux/amd64 +2 more`
 * The `title` is the newline-joined full list, for hover tooltip.
 *
 * BuildKit attestation manifests (SBOM / provenance) ship with
 * `platform: {os: "unknown", architecture: "unknown"}` and aren't
 * actually runnable — filter them out so summary cells show only
 * the platforms a user could pull. Detail views still call
 * `formatPlatform` directly and see the raw list.
 */
export function compactArchLabel(
  platforms: ReadonlyArray<Pick<PlatformEntry, 'os' | 'architecture' | 'variant'>>,
  formatMore: (platform: string, count: number) => string,
): { label: string; title: string } {
  const runnable = platforms.filter((p) => p.os !== 'unknown');
  const formatted = runnable.map(formatPlatform);
  const title = formatted.join('\n');
  if (formatted.length === 0) return { label: '-', title: '' };
  if (formatted.length === 1) return { label: formatted[0], title };
  if (formatted.length === 2) return { label: formatted.join(', '), title };
  return { label: formatMore(formatted[0], formatted.length - 1), title };
}
