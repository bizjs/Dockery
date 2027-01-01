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
      .mockResolvedValue();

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

  it('removes sibling tags sharing the same digest on single-tag delete and clamps page', async () => {
    vi.mocked(registryService.getTagDetails).mockResolvedValue({
      registryHost: 'registry.example.com',
      items: [
        { imageName: 'team/app', tag: 'v2.0.0', digest: distinctDigest, size: 100, layers: 1 },
        { imageName: 'team/app', tag: 'v1.0.0', digest: sharedDigest, size: 100, layers: 1 },
        { imageName: 'team/app', tag: 'latest', digest: sharedDigest, size: 100, layers: 1 },
      ],
    });
    vi.mocked(registryService.deleteImageTag).mockResolvedValue();

    const vm = new TestableTagListViewModel();
    vm.setPageSize(1);
    await vm.setImageName('team/app');
    expect(vm.state.registryHost).toBe('registry.example.com');
    vm.setPage(2);

    const target = vm.state.tagList.find((t) => t.tag === 'v1.0.0')!;
    vm.openDeleteDialog(target);
    await vm.deleteTag();

    expect(registryService.deleteImageTag).toHaveBeenCalledTimes(1);
    expect(registryService.deleteImageTag).toHaveBeenCalledWith('team/app', 'v1.0.0');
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
    vi.mocked(registryService.deleteImageTag).mockResolvedValue();

    const vm = new TestableTagListViewModel();
    await vm.setImageName('team/app');
    vm.toggleTagSelection('latest');
    vm.toggleTagSelection('v1.0.0');

    const res = await vm.bulkDelete();

    expect(res).toEqual({ deleted: 2, failed: [] });
    expect(registryService.deleteImageTag).toHaveBeenCalledTimes(1);
    expect(registryService.deleteImageTag).toHaveBeenCalledWith('team/app', 'latest');
    expect(vm.state.tagList.map((t) => t.tag)).toEqual(['v2.0.0']);
    expect(vm.state.selectedTags).toEqual([]);
  });
});
