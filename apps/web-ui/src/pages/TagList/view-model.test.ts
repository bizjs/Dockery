import { beforeEach, describe, expect, it, vi } from 'vitest';

import * as registryService from '@/services/registry.service';
import { TagListViewModel } from './view-model';

class TestableTagListViewModel extends TagListViewModel {
  get state() {
    return this.data;
  }
}

vi.mock('@/services/registry.service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/registry.service')>();
  return {
    ...actual,
    getTagDetails: vi.fn(),
    deleteImageTag: vi.fn(),
  };
});

describe('TagListViewModel shared-digest deletion', () => {
  const sharedDigest = 'sha256:1111111111111111111111111111111111111111111111111111111111111111';
  const distinctDigest = 'sha256:2222222222222222222222222222222222222222222222222222222222222222';

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it.each(['cancel', 'retry'])('keeps the list visible after a failed delete and %s', async (action) => {
    const latest = { imageName: 'team/app', tag: 'latest', digest: sharedDigest, size: 1, layers: 1 };
    const other = { ...latest, tag: 'other', digest: distinctDigest };
    vi.mocked(registryService.getTagDetails).mockResolvedValue({ items: [latest, other] });
    vi.mocked(registryService.deleteImageTag)
      .mockRejectedValueOnce(new Error('delete failed'))
      .mockResolvedValue(sharedDigest);

    const vm = new TestableTagListViewModel();
    await vm.setImageName('team/app');
    vm.openDeleteDialog(latest);
    await expect(vm.deleteTag()).rejects.toThrow('delete failed');
    expect(vm.state.error).toBeNull();
    expect(vm.state.deleting).toBe(false);
    expect(vm.state.tagList).toHaveLength(2);

    if (action === 'cancel') vm.closeDeleteDialog();
    else await vm.deleteTag();
    expect(vm.state.deleteDialogOpen).toBe(false);
    expect(vm.state.error).toBeNull();
    expect(vm.state.tagList).toHaveLength(action === 'cancel' ? 2 : 1);
  });

  it.each([true, false])('reconciles failed aliases after a later success (other failure: %s)', async (otherFails) => {
    const latest = { imageName: 'team/app', tag: 'latest', digest: sharedDigest, size: 1, layers: 1 };
    const alias = { ...latest, tag: 'stable' };
    const other = { ...latest, tag: 'other', digest: distinctDigest };
    vi.mocked(registryService.getTagDetails).mockResolvedValueOnce({ items: [latest, alias, other] }).mockResolvedValueOnce({ items: [other] });
    const remove = vi.mocked(registryService.deleteImageTag)
      .mockRejectedValueOnce(new Error('first alias failed'))
      .mockResolvedValueOnce(sharedDigest);
    if (otherFails) remove.mockRejectedValueOnce(new Error('other failed'));

    const vm = new TestableTagListViewModel();
    await vm.setImageName('team/app');
    vm.toggleTagSelection('latest');
    vm.toggleTagSelection('stable');
    if (otherFails) vm.toggleTagSelection('other');
    vm.openBulkDeleteDialog();

    const failed = otherFails ? ['other'] : [];
    expect(await vm.bulkDelete()).toEqual({ deleted: 2, failed, changed: 0 });
    expect(vm.state.tagList.map(t => t.tag)).toEqual(['other']);
    expect(vm.state.selectedTags).toEqual(failed);
    expect(vm.state.bulkDeleteFailed).toEqual(failed);
    expect(vm.state.bulkDeleteDialogOpen).toBe(otherFails);
  });

  it('removes sibling tags sharing the same digest on single-tag delete and clamps page', async () => {
    vi.mocked(registryService.getTagDetails).mockResolvedValue({
      registryHost: 'registry.example.com',
      items: [
        { imageName: 'team/app', tag: 'v2.0.0', digest: distinctDigest, size: 100, layers: 1 },
        { imageName: 'team/app', tag: 'v1.0.0', digest: sharedDigest, size: 100, layers: 1 },
        { imageName: 'team/app', tag: 'latest', digest: sharedDigest, size: 100, layers: 1 },
      ],
    });
    vi.mocked(registryService.deleteImageTag).mockResolvedValue(sharedDigest);

    const vm = new TestableTagListViewModel();
    vm.setPageSize(1);
    await vm.setImageName('team/app');
    expect(vm.state.registryHost).toBe('registry.example.com');
    vm.setPage(2);

    const target = vm.state.tagList.find((t) => t.tag === 'v1.0.0')!;
    vi.mocked(registryService.getTagDetails).mockResolvedValueOnce({
      items: vm.state.tagList.filter(t => t.tag === 'v2.0.0'),
    });
    vm.openDeleteDialog(target);
    await vm.deleteTag();

    expect(registryService.deleteImageTag).toHaveBeenCalledTimes(1);
    expect(registryService.deleteImageTag).toHaveBeenCalledWith('team/app', 'v1.0.0', sharedDigest);
    expect(vm.state.tagList.map((t) => t.tag)).toEqual(['v2.0.0']);
    expect(vm.state.page).toBe(0);
  });

  it('deduplicates DELETE requests by digest during bulkDelete', async () => {
    vi.mocked(registryService.getTagDetails).mockResolvedValue({
      items: [
        { imageName: 'team/app', tag: 'latest', digest: sharedDigest, size: 100, layers: 1 },
        { imageName: 'team/app', tag: 'v1.0.0', digest: sharedDigest, size: 100, layers: 1 },
        { imageName: 'team/app', tag: 'v2.0.0', digest: distinctDigest, size: 200, layers: 1 },
      ],
    });
    vi.mocked(registryService.deleteImageTag).mockResolvedValue(sharedDigest);

    const vm = new TestableTagListViewModel();
    await vm.setImageName('team/app');
    vm.toggleTagSelection('latest');
    vm.toggleTagSelection('v1.0.0');

    vi.mocked(registryService.getTagDetails).mockResolvedValueOnce({
      items: vm.state.tagList.filter(t => t.tag === 'v2.0.0'),
    });
    const res = await vm.bulkDelete();

    expect(res).toEqual({ deleted: 2, failed: [], changed: 0 });
    expect(registryService.deleteImageTag).toHaveBeenCalledTimes(1);
    expect(registryService.deleteImageTag).toHaveBeenCalledWith('team/app', 'latest', sharedDigest);
    expect(vm.state.tagList.map((t) => t.tag)).toEqual(['v2.0.0']);
    expect(vm.state.selectedTags).toEqual([]);
  });

  it.each(['single', 'bulk'])('stops a stale %s deletion and reloads before reconfirmation', async (mode) => {
    const latest = { imageName: 'team/app', tag: 'latest', digest: sharedDigest, size: 1, layers: 1 };
    const other = { ...latest, tag: 'other', digest: distinctDigest };
    vi.mocked(registryService.getTagDetails)
      .mockResolvedValueOnce({ items: [latest, other] })
      .mockResolvedValueOnce({ items: [{ ...latest, digest: distinctDigest }, other] });
    vi.mocked(registryService.deleteImageTag).mockRejectedValueOnce(new registryService.ManifestChangedError());

    const vm = new TestableTagListViewModel();
    await vm.setImageName('team/app');
    if (mode === 'single') {
      vm.openDeleteDialog(latest);
      await expect(vm.deleteTag()).rejects.toBeInstanceOf(registryService.ManifestChangedError);
    } else {
      vm.toggleTagSelection('latest');
      vm.toggleTagSelection('other');
      vm.openBulkDeleteDialog();
      await expect(vm.bulkDelete()).rejects.toBeInstanceOf(registryService.ManifestChangedError);
    }
    expect(registryService.deleteImageTag).toHaveBeenCalledExactlyOnceWith('team/app', 'latest', sharedDigest);
    expect(vm.state.deleteDialogOpen).toBe(false);
    expect(vm.state.bulkDeleteDialogOpen).toBe(false);
    expect(vm.state.selectedTags).toEqual([]);
    expect(vm.state.tagList.find(t => t.tag === 'latest')?.digest).toBe(distinctDigest);
  });

  it('checks every selected digest before issuing the first DELETE', async () => {
    const first = { imageName: 'team/app', tag: 'latest', digest: sharedDigest, size: 1, layers: 1 };
    const partial = { ...first, tag: 'partial', digest: '' };
    vi.mocked(registryService.getTagDetails).mockResolvedValue({ items: [first, partial] });
    const vm = new TestableTagListViewModel();
    await vm.setImageName('team/app');
    vm.toggleTagSelection('latest');
    vm.toggleTagSelection('partial');
    vm.openBulkDeleteDialog();
    await expect(vm.bulkDelete()).rejects.toBeInstanceOf(registryService.ManifestChangedError);
    expect(registryService.deleteImageTag).not.toHaveBeenCalled();
    expect(registryService.getTagDetails).toHaveBeenCalledTimes(2);
    expect(vm.state.selectedTags).toEqual([]);
    expect(vm.state.bulkDeleteDialogOpen).toBe(false);
    expect(vm.state.bulkDeleting).toBe(false);
  });

  it('keeps a moved alias visible without counting or retrying it', async () => {
    const first = { imageName: 'team/app', tag: 'latest', digest: sharedDigest, size: 1, layers: 1 };
    const alias = { ...first, tag: 'stable' };
    const moved = { ...alias, digest: distinctDigest };
    vi.mocked(registryService.getTagDetails)
      .mockResolvedValueOnce({ items: [first, alias] })
      .mockResolvedValueOnce({ items: [moved] });
    vi.mocked(registryService.deleteImageTag).mockResolvedValue(sharedDigest);
    const vm = new TestableTagListViewModel();
    await vm.setImageName('team/app');
    vm.toggleTagSelection('latest');
    vm.toggleTagSelection('stable');
    expect(await vm.bulkDelete()).toEqual({ deleted: 1, failed: [], changed: 1 });
    expect(vm.state.tagList).toEqual([moved]);
    expect(vm.state.selectedTags).toEqual([]);
    expect(registryService.deleteImageTag).toHaveBeenCalledTimes(1);
  });

  it('keeps a moved sibling after a single delete', async () => {
    const first = { imageName: 'team/app', tag: 'latest', digest: sharedDigest, size: 1, layers: 1 };
    const alias = { ...first, tag: 'stable' };
    const moved = { ...alias, digest: distinctDigest };
    vi.mocked(registryService.getTagDetails)
      .mockResolvedValueOnce({ items: [first, alias] })
      .mockResolvedValueOnce({ items: [moved] });
    vi.mocked(registryService.deleteImageTag).mockResolvedValue(sharedDigest);
    const vm = new TestableTagListViewModel();
    await vm.setImageName('team/app');
    vm.openDeleteDialog(first);
    await vm.deleteTag();
    expect(vm.state.tagList).toEqual([moved]);
    expect(vm.state.deleteDialogOpen).toBe(false);
  });

  it.each(['single', 'bulk'])('refreshes a missing %s target without retrying it', async mode => {
    const tag = { imageName: 'team/app', tag: 'gone', digest: sharedDigest, size: 1, layers: 1 };
    vi.mocked(registryService.getTagDetails)
      .mockResolvedValueOnce({ items: [tag] })
      .mockResolvedValueOnce({ items: [] });
    vi.mocked(registryService.deleteImageTag).mockRejectedValueOnce(new registryService.ManifestMissingError());
    const vm = new TestableTagListViewModel();
    await vm.setImageName('team/app');
    if (mode === 'single') {
      vm.openDeleteDialog(tag);
      await expect(vm.deleteTag()).rejects.toBeInstanceOf(registryService.ManifestMissingError);
    } else {
      vm.toggleTagSelection(tag.tag);
      vm.openBulkDeleteDialog();
      await expect(vm.bulkDelete()).rejects.toBeInstanceOf(registryService.ManifestMissingError);
    }
    expect(vm.state.tagList).toEqual([]);
    expect(vm.state.selectedTags).toEqual([]);
    expect(vm.state.deleteDialogOpen || vm.state.bulkDeleteDialogOpen).toBe(false);
    expect(registryService.deleteImageTag).toHaveBeenCalledTimes(1);
  });
});
