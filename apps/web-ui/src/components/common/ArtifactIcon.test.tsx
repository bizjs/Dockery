import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import './../../i18n';
import { ArtifactBadge, ArtifactIcon } from './ArtifactIcon';
import {
  formatArtifactReference,
  formatPullCommand,
  getArtifactIconGroup,
  normalizeArtifactKind,
} from './artifact-helpers';

describe('ArtifactIcon helpers', () => {
  it('normalizes unknown or empty kinds to image', () => {
    expect(normalizeArtifactKind(undefined)).toBe('image');
    expect(normalizeArtifactKind('')).toBe('image');
    expect(normalizeArtifactKind('something-else')).toBe('image');
    expect(normalizeArtifactKind('helm')).toBe('helm');
  });

  it('maps 7 detail kinds onto 4 list icon groups', () => {
    expect(getArtifactIconGroup('image')).toBe('image');
    expect(getArtifactIconGroup('helm')).toBe('helm');
    expect(getArtifactIconGroup('signature')).toBe('security');
    expect(getArtifactIconGroup('attestation')).toBe('security');
    expect(getArtifactIconGroup('sbom')).toBe('security');
    expect(getArtifactIconGroup('wasm')).toBe('artifact');
    expect(getArtifactIconGroup('artifact')).toBe('artifact');
  });

  it('formats artifact references with or without env registryHost', () => {
    expect(formatArtifactReference('team/app', '1.0.0', 'registry.example.com')).toBe(
      'registry.example.com/team/app:1.0.0',
    );
    expect(formatArtifactReference('team/app', '1.0.0', '')).toBe('team/app:1.0.0');
    expect(formatArtifactReference('team/app', '1.0.0', undefined)).toBe('team/app:1.0.0');
  });

  it('formats tailored full pull commands and degrades when registryHost is unset', () => {
    expect(
      formatPullCommand({
        repo: 'team/app',
        tag: 'v1.2.3',
        kind: 'image',
        registryHost: 'registry.example.com',
      }),
    ).toBe('docker pull registry.example.com/team/app:v1.2.3');

    expect(
      formatPullCommand({
        repo: 'team/app',
        tag: 'v1.2.3',
        kind: 'image',
        registryHost: '',
      }),
    ).toBe('docker pull team/app:v1.2.3');

    expect(
      formatPullCommand({
        repo: 'charts/nginx',
        tag: '1.4.0',
        kind: 'helm',
        registryHost: 'localhost:5001',
      }),
    ).toBe('helm pull oci://localhost:5001/charts/nginx --version 1.4.0');

    expect(
      formatPullCommand({
        repo: 'charts/nginx',
        tag: '1.4.0',
        kind: 'helm',
      }),
    ).toBe('helm pull oci://charts/nginx --version 1.4.0');

    // Non-semver or `v`-prefixed Helm tags degrade safely to oras pull
    expect(
      formatPullCommand({
        repo: 'charts/nginx',
        tag: 'canary',
        kind: 'helm',
        registryHost: 'localhost:5001',
      }),
    ).toBe('oras pull localhost:5001/charts/nginx:canary');

    expect(
      formatPullCommand({
        repo: 'charts/nginx',
        tag: 'v1.4.0',
        kind: 'helm',
        registryHost: 'localhost:5001',
      }),
    ).toBe('oras pull localhost:5001/charts/nginx:v1.4.0');

    for (const kind of ['signature', 'attestation', 'sbom', 'wasm', 'artifact'] as const) {
      expect(
        formatPullCommand({
          repo: 'team/artifact',
          tag: 'latest',
          kind,
          registryHost: 'reg.internal:5000',
        }),
      ).toBe('oras pull reg.internal:5000/team/artifact:latest');
    }
  });

  it('renders 4-group icon with 7-kind tooltip and 7-kind detail badge', () => {
    const { container } = render(
      <div>
        <ArtifactIcon kind="sbom" rawType="application/vnd.cyclonedx+json" />
        <ArtifactBadge kind="helm" rawType="application/vnd.cncf.helm.config.v1+json" />
      </div>,
    );

    const iconEl = container.querySelector('[data-artifact-group="security"]');
    expect(iconEl).not.toBeNull();
    expect(iconEl?.getAttribute('data-artifact-kind')).toBe('sbom');
    expect(iconEl?.getAttribute('title')).toContain('application/vnd.cyclonedx+json');

    expect(screen.getByText(/Helm/i)).toBeInTheDocument();
  });
});
