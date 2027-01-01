import { beforeEach, expect, it, vi } from 'vitest';
import { auditService, type AuditList } from '@/services/audit.service';
import { AuditViewModel } from './view-model';

vi.mock('@/services/audit.service', () => ({ auditService: { list: vi.fn() } }));

class TestAuditViewModel extends AuditViewModel {
  get state() {
    return this.data;
  }
}

function pendingList() {
  let resolve!: (value: AuditList) => void;
  let reject!: (reason: Error) => void;
  const promise = new Promise<AuditList>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

beforeEach(() => {
  vi.mocked(auditService.list).mockReset();
});

it.each(['success', 'failure'])('ignores an older %s after a page-size change', async (outcome) => {
  const first = pendingList();
  const entry = { id: 7, ts: 1, actor: 'admin', action: 'gc.completed', success: true };
  vi.mocked(auditService.list)
    .mockReturnValueOnce(first.promise)
    .mockResolvedValueOnce({ items: [entry], total: 100 });
  const vm = new TestAuditViewModel();
  const oldRequest = vm.reload();
  await vm.setLimit(100);
  vm.toggleExpand(entry.id);

  if (outcome === 'success') first.resolve({ items: [], total: 50 });
  else first.reject(new Error('stale failure'));
  await oldRequest;

  expect(vm.state.items).toEqual([entry]);
  expect(vm.state.total).toBe(100);
  expect(vm.state.expanded.has(entry.id)).toBe(true);
  expect(vm.state.error).toBeNull();
  expect(vm.state.loading).toBe(false);
});

it('keeps loading until the latest request settles and shows its error', async () => {
  const first = pendingList();
  const latest = pendingList();
  vi.mocked(auditService.list).mockReturnValueOnce(first.promise).mockReturnValueOnce(latest.promise);
  const vm = new TestAuditViewModel();
  const oldRequest = vm.reload();
  const newRequest = vm.setLimit(100);
  first.resolve({ items: [], total: 50 });
  await oldRequest;
  expect(vm.state.loading).toBe(true);

  latest.reject(new Error('current failure'));
  await newRequest;
  expect(vm.state.error).toBe('audit.loadError');
  expect(vm.state.loading).toBe(false);
});

it('removes old rows and expanded details when a new filter fails and allows retry', async () => {
  const pending = pendingList();
  const entry = { id: 1, ts: 1, actor: 'alice', action: 'auth.login.success', success: true };
  vi.mocked(auditService.list)
    .mockResolvedValueOnce({ items: [entry], total: 1 })
    .mockReturnValueOnce(pending.promise)
    .mockResolvedValueOnce({ items: [{ ...entry, actor: 'bob' }], total: 1 });
  const vm = new TestAuditViewModel();
  await vm.reload();
  vm.toggleExpand(entry.id);
  vm.setField('actor', 'bob');
  const request = vm.applyFilters();
  expect(vm.state.items).toEqual([]);
  pending.reject(new Error('offline'));
  await request;
  expect(vm.state.error).toBe('audit.loadError');
  expect(vm.state.items).toEqual([]);
  expect(vm.state.total).toBe(0);
  expect(vm.state.expanded.size).toBe(0);
  await vm.reload();
  expect(auditService.list).toHaveBeenLastCalledWith(expect.objectContaining({ actor: 'bob' }));
  expect(vm.state.items[0].actor).toBe('bob');
  expect(vm.state.error).toBeNull();
});
