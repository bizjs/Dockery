import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { CatalogViewModel } from './view-model';

// Mock the entire service module — getOverview is the only import the
// VM uses, and we replace it with a controllable spy.
vi.mock('@/services/registry.service', () => ({
  getOverview: vi.fn(),
}));

// Import the mocked fn after vi.mock so the spy reference is stable.
import { getOverview } from '@/services/registry.service';
const getOverviewMock = vi.mocked(getOverview);

const emptyResponse = { items: [], total: 0, page: 0, page_size: 50 };

beforeEach(() => {
  vi.useFakeTimers();
  getOverviewMock.mockReset();
  getOverviewMock.mockResolvedValue(emptyResponse);
});

afterEach(() => {
  vi.useRealTimers();
});

// bizify makes `data` / `fetch` protected (the VM is meant to be driven
// through React). These pure-logic tests don't render, so we reach past
// the access modifier via this alias. Reading `data` directly is fine —
// it's a valtio proxy, so property reads are synchronous, no snapshot
// needed.
type VMState = {
  searchQuery: string;
  sort: string;
  sortDirection: string;
  page: number;
  pageSize: number;
};
const peek = (vm: CatalogViewModel) =>
  (vm as unknown as { data: VMState; fetch(): Promise<void> });

// `onMount` normally fires the initial fetch (via useViewModel in the
// component layer). Here we await `fetch` directly so the bootstrap
// request is settled and cleared before each test exercises behaviour.
async function newVM(): Promise<CatalogViewModel> {
  const vm = new CatalogViewModel();
  await peek(vm).fetch();
  getOverviewMock.mockClear();
  return vm;
}

describe('CatalogViewModel', () => {
  describe('setSearchQuery', () => {
    it('debounces fetch calls on rapid typing', async () => {
      const vm = await newVM();

      vm.setSearchQuery('a');
      vm.setSearchQuery('al');
      vm.setSearchQuery('ali');
      vm.setSearchQuery('alic');
      vm.setSearchQuery('alice');

      // State updates are synchronous so the input box stays responsive.
      expect(peek(vm).data.searchQuery).toBe('alice');
      // Fetch must NOT have fired yet.
      expect(getOverviewMock).not.toHaveBeenCalled();

      // Advance past the 300 ms debounce window.
      await vi.advanceTimersByTimeAsync(300);

      // Exactly one fetch, with the final search term.
      expect(getOverviewMock).toHaveBeenCalledTimes(1);
      expect(getOverviewMock).toHaveBeenCalledWith(
        expect.objectContaining({ q: 'alice' }),
      );
    });

    it('resets page to 0 when search changes', async () => {
      const vm = await newVM();
      // Jump to a non-zero page first.
      vm.setPage(3);
      expect(peek(vm).data.page).toBe(3);
      await vi.advanceTimersByTimeAsync(0);

      vm.setSearchQuery('foo');
      expect(peek(vm).data.page).toBe(0);
    });
  });

  describe('toggleSort', () => {
    it('flips direction when clicking the active column', async () => {
      const vm = await newVM();
      // Default is { sort: 'updated', direction: 'desc' } — newest first.
      expect(peek(vm).data.sort).toBe('updated');
      expect(peek(vm).data.sortDirection).toBe('desc');

      vm.toggleSort('updated');
      expect(peek(vm).data.sortDirection).toBe('asc');

      vm.toggleSort('updated');
      expect(peek(vm).data.sortDirection).toBe('desc');
    });

    it('switches to column-appropriate default direction when changing columns', async () => {
      const vm = await newVM();
      // Size → desc (biggest first)
      vm.toggleSort('size');
      expect(peek(vm).data.sort).toBe('size');
      expect(peek(vm).data.sortDirection).toBe('desc');

      // Back to name → asc
      vm.toggleSort('name');
      expect(peek(vm).data.sort).toBe('name');
      expect(peek(vm).data.sortDirection).toBe('asc');

      // Updated → desc (newest first)
      vm.toggleSort('updated');
      expect(peek(vm).data.sortDirection).toBe('desc');

      // Tags → desc (most first)
      vm.toggleSort('tags');
      expect(peek(vm).data.sortDirection).toBe('desc');
    });

    it('resets page to 0 on sort change', async () => {
      const vm = await newVM();
      vm.setPage(2);
      expect(peek(vm).data.page).toBe(2);

      vm.toggleSort('size');
      expect(peek(vm).data.page).toBe(0);
    });

    it('cancels a pending debounced search fetch', async () => {
      const vm = await newVM();
      vm.setSearchQuery('alice');
      // Immediately toggle sort — the pending debounced search should
      // be cancelled, leaving only toggleSort's immediate fetch.
      vm.toggleSort('size');

      // Advance past the debounce; if cancel failed, a second fetch
      // would fire here.
      await vi.advanceTimersByTimeAsync(300);

      expect(getOverviewMock).toHaveBeenCalledTimes(1);
      expect(getOverviewMock).toHaveBeenCalledWith(
        expect.objectContaining({ sort: 'size', direction: 'desc' }),
      );
    });
  });

  describe('setPageSize', () => {
    it('resets page to 0', async () => {
      const vm = await newVM();
      vm.setPage(5);
      expect(peek(vm).data.page).toBe(5);

      vm.setPageSize(100);
      expect(peek(vm).data.page).toBe(0);
      expect(peek(vm).data.pageSize).toBe(100);
    });
  });

  describe('setPage', () => {
    it('clamps negative page to 0', async () => {
      const vm = await newVM();
      vm.setPage(-5);
      expect(peek(vm).data.page).toBe(0);
    });

    it('fires fetch immediately without debounce', async () => {
      const vm = await newVM();
      vm.setPage(1);
      // Synchronous — no debounce, fetch is awaited on microtask queue.
      await vi.runAllTimersAsync();
      expect(getOverviewMock).toHaveBeenCalledTimes(1);
      expect(getOverviewMock).toHaveBeenCalledWith(
        expect.objectContaining({ page: 1 }),
      );
    });

    it('reloads the last page when the requested page is out of range but images exist', async () => {
      const vm = await newVM();
      const image = { repo: 'alice/app', tag_count: 1, size: 0, pull_count: 0, refreshed_at: 0 };
      getOverviewMock
        .mockResolvedValueOnce({ ...emptyResponse, page: 3, total: 1 })
        .mockResolvedValueOnce({ ...emptyResponse, items: [image], total: 1 });

      vm.setPage(3);
      await vi.runAllTimersAsync();

      expect(getOverviewMock).toHaveBeenCalledTimes(2);
      expect(getOverviewMock).toHaveBeenNthCalledWith(1, expect.objectContaining({ page: 3 }));
      expect(getOverviewMock).toHaveBeenNthCalledWith(2, expect.objectContaining({ page: 0 }));
      expect(peek(vm).data.page).toBe(0);
    });
  });

  describe('refresh', () => {
    it('fires fetch with current params and cancels pending debounce', async () => {
      const vm = await newVM();
      vm.setSearchQuery('foo');
      // Don't wait for debounce; refresh should cancel it.
      await vm.refresh();
      await vi.advanceTimersByTimeAsync(300);

      expect(getOverviewMock).toHaveBeenCalledTimes(1);
      expect(getOverviewMock).toHaveBeenCalledWith(
        expect.objectContaining({ q: 'foo' }),
      );
    });
  });

});
