import { Trans, useTranslation } from 'react-i18next';
import { useEffect, useMemo } from 'react';
import { useParams, useNavigate, useLocation } from 'react-router';
import { useViewModel } from 'bizify';
import { ManifestChangedError, ManifestMissingError } from '@/services/registry.service';
import { TagListViewModel } from './view-model';
import { TagTable } from './TagTable';
import { TagDetailDrawer } from './TagDetailDrawer';
import { ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight, Trash2, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { formatBinarySize, formatDateTime } from '@/utils';
import { ArtifactIcon } from '@/components/common/ArtifactIcon';
import { compactArchLabel } from './platforms';
import { toast } from 'sonner';
import { currentUserViewModel } from '@/hooks/use-current-user';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';

function deletionErrorKey(err: unknown) {
  if (err instanceof ManifestMissingError) return 'tags.manifestMissing';
  if (err instanceof ManifestChangedError) return 'tags.digestChanged';
  return 'tags.error.remove';
}

const PAGE_SIZE_OPTIONS = [25, 50, 100, 200];

export default function TagList() {
  const { t, i18n } = useTranslation();
  const { image } = useParams<{ image: string }>();
  const navigate = useNavigate();
  const location = useLocation();
  const vm = useViewModel(TagListViewModel);
  const snapshot = vm.useSnapshot();
  const meSnap = currentUserViewModel.useSnapshot();
  // Role `view` can only pull; hide delete affordances to match server policy.
  const canDelete = meSnap.user?.role === 'admin' || meSnap.user?.role === 'write';

  // Go back through history so the catalog's search / sort / pagination
  // (carried in its URL query) is restored exactly. `location.key` is
  // 'default' only when this is the first entry in the session's history
  // (deep link / refresh on the detail page) — there's nothing to go
  // back to, so fall back to a clean catalog.
  const handleBack = () => (location.key !== 'default' ? navigate(-1) : navigate('/'));

  useEffect(() => {
    const decodedImage = decodeURIComponent(image || '');
    vm.setImageName(decodedImage);
  }, [vm, image]);

  // Slice the sorted list for the current page. Kept in the component
  // because Valtio class getters don't subscribe via useSnapshot.
  const pageCount = useMemo(
    () => Math.max(1, Math.ceil(snapshot.tagList.length / snapshot.pageSize)),
    [snapshot.tagList.length, snapshot.pageSize],
  );
  const pagedTags = useMemo(() => {
    const start = snapshot.page * snapshot.pageSize;
    return snapshot.tagList.slice(start, start + snapshot.pageSize);
  }, [snapshot.tagList, snapshot.page, snapshot.pageSize]);

  const selectedSet = useMemo(() => new Set(snapshot.selectedTags), [snapshot.selectedTags]);
  const pageTagNames = useMemo(() => pagedTags.map((t) => t.tag), [pagedTags]);
  const allOnPageSelected =
    pageTagNames.length > 0 && pageTagNames.every((t) => selectedSet.has(t));
  const someOnPageSelected =
    !allOnPageSelected && pageTagNames.some((t) => selectedSet.has(t));

  const primaryTag = useMemo(
    () =>
      snapshot.tagList.find(
        (item) =>
          item.artifactKind !== 'signature' &&
          item.artifactKind !== 'attestation' &&
          item.artifactKind !== 'sbom',
      ) ?? snapshot.tagList[0],
    [snapshot.tagList],
  );

  if (!snapshot.image) {
    return (
      <div className="text-center py-12">
        <p className="text-destructive">{t('tags.missingImage')}</p>
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex items-center gap-4">
        <Button variant="ghost" size="sm" onClick={handleBack}>
          <ChevronLeft className="h-4 w-4" />
          {t('common.back')}
        </Button>
        <div className="flex-1 min-w-0">
          <div className="flex items-center gap-2.5">
            {!snapshot.loading && primaryTag && (
              <ArtifactIcon
                kind={primaryTag.artifactKind}
                rawType={primaryTag.artifactType}
                className="h-5 w-5"
              />
            )}
            <h2 className="text-2xl font-bold truncate">{snapshot.image}</h2>
          </div>
          <p className="text-sm text-muted-foreground mt-1 min-h-5">
            {!snapshot.loading && snapshot.error !== 'tags.error.load'
              ? t('tags.count', { count: snapshot.tagList.length })
              : '\u00a0'}
          </p>
        </div>
      </div>

      {/* Loading state */}
      {snapshot.loading && (
        <div className="text-center py-12">
          <p className="text-muted-foreground">{t('tags.loading')}</p>
        </div>
      )}

      {/* Error state */}
      {snapshot.error && (
        <div className="text-center py-12">
          <p className="text-destructive">{t(snapshot.error)}</p>
        </div>
      )}

      {/* Empty state */}
      {!snapshot.loading && !snapshot.error && snapshot.tagList.length === 0 && (
        <div className="text-center py-12">
          <p className="text-muted-foreground">{t('tags.empty')}</p>
        </div>
      )}

      {/* Bulk-selection toolbar */}
      {canDelete && snapshot.selectedTags.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border bg-muted/40 px-4 py-2">
          <div className="flex items-center gap-2 text-sm">
            <span className="text-muted-foreground">
              <Trans i18nKey="tags.selected" values={{ count: snapshot.selectedTags.length }} />
            </span>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => vm.clearSelection()}
              className="h-7 px-2 text-xs"
            >
              <X className="h-3 w-3" />
              {t('tags.clearSelection')}
            </Button>
          </div>
          <Button
            variant="destructive"
            size="sm"
            onClick={() => vm.openBulkDeleteDialog()}
            className="h-8"
          >
            <Trash2 className="h-4 w-4" />
            {t('tags.bulkDelete', { count: snapshot.selectedTags.length })}
          </Button>
        </div>
      )}

      {/* Tags table */}
      {!snapshot.loading && !snapshot.error && snapshot.tagList.length > 0 && (
        <>
          <TagTable
            sortField={snapshot.sortField}
            sortDirection={snapshot.sortDirection}
            onSort={(field) => vm.setSorting(field)}
            showSelectionColumn={canDelete}
            allOnPageSelected={allOnPageSelected}
            someOnPageSelected={someOnPageSelected}
            onToggleSelectPage={() => vm.toggleSelectPage(pageTagNames)}
          >
            {pagedTags.map((tagInfo) => (
              <tr key={tagInfo.tag} className="border-b">
                {canDelete && (
                  <td className="px-4 py-3 w-10 align-middle *:[[role=checkbox]]:translate-y-0.5">
                    <Checkbox
                      checked={selectedSet.has(tagInfo.tag)}
                      onClick={(e) =>
                        vm.toggleTagSelection(tagInfo.tag, { shift: e.shiftKey })
                      }
                      aria-label={t('tags.select', { tag: tagInfo.tag })}
                    />
                  </td>
                )}
                <td className="px-4 py-3">
                  <div className="inline-flex items-center gap-2">
                    <ArtifactIcon
                      kind={tagInfo.artifactKind}
                      rawType={tagInfo.artifactType}
                    />
                    <span>{tagInfo.tag}</span>
                  </div>
                </td>
                <td className="px-4 py-3 text-muted-foreground w-32">
                  {formatBinarySize(tagInfo.size)}
                </td>
                <td className="px-4 py-3 text-muted-foreground w-50 min-w-50 tabular-nums">
                  {formatDateTime(tagInfo.created)}
                </td>
                <td className="px-4 py-3 text-muted-foreground font-mono text-xs">
                  <div className="truncate">{tagInfo.digest ? tagInfo.digest : '-'}</div>
                </td>
                <td className="px-4 py-3 text-muted-foreground w-65">
                  {tagInfo.platforms && tagInfo.platforms.length > 0 ? (
                    (() => {
                      const { label, title } = compactArchLabel(tagInfo.platforms, (platform, count) =>
                        t('common.morePlatforms', { platform, count }),
                      );
                      return <span title={title}>{label}</span>;
                    })()
                  ) : (
                    <>{tagInfo.architecture || '-'}</>
                  )}
                </td>
                <td className="px-4 py-3 text-right">
                  <div className="flex items-center justify-end gap-3">
                    <button
                      onClick={() => vm.openDrawer(tagInfo)}
                      className="text-primary hover:underline text-sm font-medium"
                    >
                      {t('tags.details')}
                    </button>
                    {canDelete && (
                      <button
                        onClick={() => vm.openDeleteDialog(tagInfo)}
                        className="text-destructive hover:underline text-sm font-medium"
                        title={t('tags.deleteLabel')}
                      >
                        {t('common.delete')}
                      </button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </TagTable>

          {/* Pagination */}
          <div className="flex flex-wrap items-center justify-between gap-3 px-1 text-sm">
            <div className="text-muted-foreground">
              <Trans
                i18nKey="common.pagination.range"
                values={{
                  from: snapshot.page * snapshot.pageSize + 1,
                  to: Math.min((snapshot.page + 1) * snapshot.pageSize, snapshot.tagList.length),
                  total: snapshot.tagList.length,
                }}
                components={{ strong: <span className="font-medium text-foreground" /> }}
              />
            </div>
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
              <div className="flex items-center gap-2">
                <span className="text-muted-foreground">{t('common.pagination.rowsPerPage')}</span>
                <Select
                  value={String(snapshot.pageSize)}
                  onValueChange={(v) => vm.setPageSize(Number(v))}
                >
                  <SelectTrigger className="h-8 w-20" aria-label={t('common.pagination.rowsPerPage')}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent position="popper">
                    {PAGE_SIZE_OPTIONS.map((n) => (
                      <SelectItem key={n} value={String(n)}>
                        {n}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="flex items-center gap-1">
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-8 w-8"
                  onClick={() => vm.setPage(0)}
                  disabled={snapshot.page === 0}
                  aria-label={t('common.pagination.first')}
                >
                  <ChevronsLeft className="h-4 w-4" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-8 w-8"
                  onClick={() => vm.setPage(snapshot.page - 1)}
                  disabled={snapshot.page === 0}
                  aria-label={t('common.pagination.previous')}
                >
                  <ChevronLeft className="h-4 w-4" />
                </Button>
                <span className="px-2 text-muted-foreground">
                  <Trans
                    i18nKey="common.pagination.page"
                    values={{ current: snapshot.page + 1, total: pageCount }}
                    components={{ strong: <span className="font-medium text-foreground" /> }}
                  />
                </span>
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-8 w-8"
                  onClick={() => vm.setPage(snapshot.page + 1)}
                  disabled={snapshot.page >= pageCount - 1}
                  aria-label={t('common.pagination.next')}
                >
                  <ChevronRight className="h-4 w-4" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-8 w-8"
                  onClick={() => vm.setPage(pageCount - 1)}
                  disabled={snapshot.page >= pageCount - 1}
                  aria-label={t('common.pagination.last')}
                >
                  <ChevronsRight className="h-4 w-4" />
                </Button>
              </div>
            </div>
          </div>
        </>
      )}

      {/* Tag Detail Drawer */}
      <TagDetailDrawer
        open={snapshot.isDrawerOpen}
        onClose={() => vm.closeDrawer()}
        tagInfo={snapshot.selectedTag}
        imageName={snapshot.image}
        registryHost={snapshot.registryHost}
      />

      {/* Single-tag Delete Confirmation Dialog */}
      <AlertDialog open={snapshot.deleteDialogOpen} onOpenChange={vm.closeDeleteDialog}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('tags.deleteTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('tags.deleteDescription', {
                tag: snapshot.tagToDelete?.tag,
                image: snapshot.image,
              })}
              <span className="mt-2 block">{t('tags.deleteWarning')}</span>
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={snapshot.deleting}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={async (e) => {
                e.preventDefault();
                try {
                  await vm.deleteTag();
                  toast.success(i18n.t('tags.manifestDeleted'));
                } catch (err) {
                  toast.error(i18n.t(deletionErrorKey(err)));
                }
              }}
              disabled={snapshot.deleting}
              className="bg-destructive hover:bg-destructive/90"
            >
              {snapshot.deleting ? t('common.deleting') : t('common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Bulk Delete Confirmation Dialog */}
      <AlertDialog
        open={snapshot.bulkDeleteDialogOpen}
        onOpenChange={(open) => !open && !snapshot.bulkDeleting && vm.closeBulkDeleteDialog()}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('tags.bulkTitle', { count: snapshot.selectedTags.length })}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {snapshot.bulkDeleting ? (
                t('tags.bulkProgress', {
                  current: snapshot.bulkDeleteProgress,
                  total: snapshot.selectedTags.length,
                })
              ) : snapshot.bulkDeleteFailed.length > 0 ? (
                <>
                  <span className="text-destructive font-medium">
                    {t('tags.bulkFailed', { count: snapshot.bulkDeleteFailed.length })}
                  </span>{' '}
                  {t('tags.bulkRetry')}
                </>
              ) : (
                <>
                  {t('tags.bulkDescription', { image: snapshot.image })}
                  <span className="mt-2 block">{t('tags.deleteWarning')}</span>
                </>
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={snapshot.bulkDeleting}>
              {snapshot.bulkDeleteFailed.length > 0 ? t('common.close') : t('common.cancel')}
            </AlertDialogCancel>
            {snapshot.bulkDeleteFailed.length === 0 && (
              <AlertDialogAction
                onClick={async (e) => {
                  e.preventDefault();
                  let result;
                  try {
                    result = await vm.bulkDelete();
                  } catch (err) {
                    toast.error(i18n.t(deletionErrorKey(err)));
                    return;
                  }
                  const { deleted, failed, changed } = result;
                  if (changed) {
                    toast.warning(i18n.t('tags.bulkChanged', { deleted, changed, failed: failed.length }));
                    return;
                  }
                  if (failed.length === 0) {
                    toast.success(i18n.t('tags.deleted', { count: deleted }));
                  } else {
                    toast.error(
                      i18n.t('tags.bulkResult', { deleted, failed: failed.length }),
                    );
                  }
                }}
                disabled={snapshot.bulkDeleting}
                className="bg-destructive hover:bg-destructive/90"
              >
                {snapshot.bulkDeleting
                  ? t('tags.bulkProgress', {
                      current: snapshot.bulkDeleteProgress,
                      total: snapshot.selectedTags.length,
                    })
                  : t('tags.bulkDelete', { count: snapshot.selectedTags.length })}
              </AlertDialogAction>
            )}
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
