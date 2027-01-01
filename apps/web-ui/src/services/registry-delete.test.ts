import { afterEach, expect, it, vi } from 'vitest';
import { api, ApiError } from './api';
import { deleteImageTag, ManifestChangedError } from './registry.service';

afterEach(() => {
  vi.restoreAllMocks();
});

it('never sends an unconditional delete for partial tag details', async () => {
  const remove = vi.spyOn(api, 'delete').mockResolvedValue(null);
  await expect(deleteImageTag('team/app', 'latest', '')).rejects.toBeInstanceOf(ManifestChangedError);
  expect(remove).not.toHaveBeenCalled();
});

it('sends the displayed digest and rejects a stale tag or unexpected response digest', async () => {
  const remove = vi.spyOn(api, 'delete')
    .mockRejectedValueOnce(new ApiError(409, 40903, 'manifest digest changed'))
    .mockResolvedValueOnce({ digest: 'sha256:other' })
    .mockResolvedValueOnce({ digest: 'sha256:abc' });
  const run = () => deleteImageTag('team/app', 'latest', 'sha256:abc');
  await expect(run()).rejects.toBeInstanceOf(ManifestChangedError);
  expect(remove).toHaveBeenCalledWith('/api/registry/team%2Fapp/manifests/latest?expected_digest=sha256%3Aabc');
  await expect(run()).rejects.toBeInstanceOf(ManifestChangedError);
  await expect(run()).resolves.toBe('sha256:abc');
});
