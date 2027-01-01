/**
 * Catalog Page — dense table view backed by /api/registry/overview.
 * The server-side repo_meta cache is kept in sync by distribution
 * webhooks + a periodic reconciler, so every interaction (sort,
 * search, pagination) is a single HTTP call with fully-populated rows.
 */

import { Trans, useTranslation } from 'react-i18next';
import { useEffect, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Check,
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
  Copy,
  RefreshCw,
} from 'lucide-react';
import { Link, useSearchParams } from 'react-router';
import { copyText } from '@bizjs/biz-utils';
import { toast } from 'sonner';

import { useViewModel } from 'bizify';
import { CatalogViewModel, type SortField } from './view-model';
import {
  KIND_FILTER_OPTIONS,
  PAGE_SIZE_OPTIONS,
  serializeCatalogParams,
} from './url-state';
import { SearchBar } from '@/components/common/SearchBar';
import { ArtifactIcon } from '@/components/common/ArtifactIcon';
import { formatArtifactReference } from '@/components/common/artifact-helpers';
import { formatBinarySize, formatDateTime } from '@/utils';
import { compactArchLabel, formatPlatform } from '../TagList/platforms';
import type {
  OverviewKindFilter,
  OverviewPlatform,
} from '@/services/registry.service';
import { Button } from '@/components/ui/button';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';

function singlePlatformLabel(p: OverviewPlatform): string {
  return formatPlatform({
    os: p.os,
    architecture: p.architecture,
    variant: p.variant,
  });
}

export default function Catalog() {
  const { t, i18n } = useTranslation();
  const vm = useViewModel(CatalogViewModel);
  const snapshot = vm.useSnapshot();
  const [, setSearchParams] = useSearchParams();

  // Mirror search / sort / pagination into the URL so it's the single
  // source of truth — surviving back-navigation from a tag-list, a
  // hard refresh, and bookmarks. The VM hydrates from the URL on
  // construct, so on mount this computes a no-op (next === current) and
  // skips the write. `replace` keeps these param tweaks out of the
  // history stack so Back returns to wherever the user came from rather
  // than stepping through every sort toggle.
  const { searchQuery, kindFilter, sort, sortDirection, page, pageSize } = snapshot;
  useEffect(() => {
    const next = serializeCatalogParams({
      searchQuery,
      kindFilter,
      sort,
      sortDirection,
      page,
      pageSize,
    });
    if (next.toString() !== new URLSearchParams(window.location.search).toString()) {
      setSearchParams(next, { replace: true });
    }
  }, [searchQuery, kindFilter, sort, sortDirection, page, pageSize, setSearchParams]);

  // Track which row's copy button was most recently clicked so the
  // icon swaps Copy → Check for ~1.5s as immediate visual feedback
  // (toast handles the message; the inline swap confirms "yes, this
  // button specifically fired").
  const [copiedRepo, setCopiedRepo] = useState<string | null>(null);
  const handleCopy = async (repo: string, tag: string) => {
    const text = formatArtifactReference(repo, tag, snapshot.registryHost);
    try {
      await copyText(text);
      setCopiedRepo(repo);
      toast.success(i18n.t('common.copied', { value: text }));
      setTimeout(() => {
        setCopiedRepo((c) => (c === repo ? null : c));
      }, 1500);
    } catch {
      toast.error(i18n.t('common.copyFailed'));
    }
  };

  const pageCount = Math.max(1, Math.ceil(snapshot.total / snapshot.pageSize));
  const currentPage = Math.min(snapshot.page, pageCount - 1);

  const sortIcon = (field: SortField) => {
    if (snapshot.sort !== field) return <ArrowUpDown className="h-4 w-4" />;
    return snapshot.sortDirection === 'asc' ? (
      <ArrowUp className="h-4 w-4" />
    ) : (
      <ArrowDown className="h-4 w-4" />
    );
  };

  const renderSortButton = (field: SortField, label: string, align: 'left' | 'right' = 'left') => (
    <Button
      variant="ghost"
      onClick={() => vm.toggleSort(field)}
      className={`h-8 px-3 ${align === 'left' ? '-ml-3' : '-mr-3'}`}
    >
      {label}
      {sortIcon(field)}
    </Button>
  );

  // Initial load = spinner owns the table. Refetch = keep old rows
  // visible with a subtle dim so sort / paging / search don't collapse
  // the layout between the click and the response.
  const initialLoading = snapshot.loading && snapshot.items.length === 0;
  const refetching = snapshot.loading && snapshot.items.length > 0;

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-4 md:flex-row md:items-center md:justify-between">
        <div>
          <h2 className="text-2xl font-bold">{t('catalog.title')}</h2>
          <p className="text-sm text-muted-foreground mt-1 min-h-5">
            {!initialLoading && !snapshot.error ? t('catalog.count', { count: snapshot.total }) : '\u00a0'}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
          <Button
            variant="outline"
            size="icon"
            onClick={() => vm.refresh()}
            disabled={snapshot.loading}
            title={t('common.refresh')}
            aria-label={t('common.refresh')}
          >
            <RefreshCw className={`h-4 w-4 ${refetching ? 'animate-spin' : ''}`} />
          </Button>
          <Select
            value={snapshot.kindFilter}
            onValueChange={(v) => vm.setKindFilter(v as OverviewKindFilter)}
          >
            <SelectTrigger
              className="flex-1 sm:w-44 sm:flex-none"
              aria-label={t('catalog.filterByType')}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent position="popper">
              {KIND_FILTER_OPTIONS.map((option) => (
                <SelectItem key={option} value={option}>
                  <span className="inline-flex items-center gap-2">
                    {option !== 'all' && (
                      <ArtifactIcon
                        kind={option === 'security' ? 'signature' : option}
                        showTooltip={false}
                        className="h-3.5 w-3.5"
                      />
                    )}
                    <span>{t(`artifact.filter.${option}`)}</span>
                  </span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <div className="w-full sm:max-w-md">
            <SearchBar
              value={snapshot.searchQuery}
              onChange={vm.setSearchQuery}
            />
          </div>
        </div>
      </div>

      {snapshot.error && (
        <div className="text-center py-12">
          <p className="text-destructive">{t(snapshot.error)}</p>
        </div>
      )}

      {!snapshot.error && (
        <div
          className={`rounded-md border transition-opacity ${
            refetching ? 'opacity-60 pointer-events-none' : ''
          }`}
        >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="px-4">
                  {renderSortButton('name', t('catalog.image'))}
                </TableHead>
                <TableHead className="w-40 px-4" title={t('catalog.latestTagHelp')}>
                  {t('catalog.latestTag')}
                </TableHead>
                <TableHead className="w-24 px-4 text-right">
                  {renderSortButton('tags', t('catalog.tagCount'), 'right')}
                </TableHead>
                <TableHead className="w-32 px-4 text-right">
                  {renderSortButton('size', t('common.size'), 'right')}
                </TableHead>
                <TableHead className="w-50 px-4">
                  {renderSortButton('updated', t('common.created'))}
                </TableHead>
                <TableHead className="w-65 px-4">{t('common.architecture')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {initialLoading && (
                <TableRow>
                  <TableCell colSpan={6} className="text-center py-8 text-muted-foreground">
                    {t('common.loading')}
                  </TableCell>
                </TableRow>
              )}
              {!initialLoading && snapshot.items.length === 0 && (
                <TableRow>
                  <TableCell colSpan={6} className="text-center py-8 text-muted-foreground">
                    {snapshot.searchQuery.trim() || snapshot.kindFilter !== 'all'
                      ? t('catalog.noMatches')
                      : t('catalog.empty')}
                  </TableCell>
                </TableRow>
              )}
              {snapshot.items.map((r) => {
                  const arch =
                    r.platforms && r.platforms.length > 1
                      ? compactArchLabel(r.platforms, (platform, count) =>
                          t('common.morePlatforms', { platform, count }),
                        )
                      : r.platforms && r.platforms.length === 1
                        ? {
                            label: singlePlatformLabel(r.platforms[0]),
                            title: singlePlatformLabel(r.platforms[0]),
                          }
                        : { label: '-', title: '' };
                  const copied = copiedRepo === r.repo;
                  return (
                    <TableRow key={r.repo}>
                      <TableCell className="px-4 font-medium">
                        {/* Only the image name drills — rest of the
                            row is inert so accidental clicks on size
                            or tag-count don't yank users away. Link
                            makes right-click "open in new tab" work,
                            and the hover treatment telegraphs the
                            affordance (primary color + underline). */}
                        <Link
                          to={`/tag-list/${encodeURIComponent(r.repo)}`}
                          className="group inline-flex items-center gap-2 text-foreground hover:text-primary"
                        >
                          <ArtifactIcon
                            kind={r.artifact_kind}
                            rawType={r.artifact_type}
                          />
                          <span className="truncate group-hover:underline underline-offset-4">
                            {r.repo}
                          </span>
                        </Link>
                      </TableCell>
                      <TableCell
                        className="px-4 font-mono text-sm text-muted-foreground"
                        title={r.latest_tag}
                      >
                        {r.latest_tag ? (
                          <div className="flex items-center gap-1.5">
                            <span className="truncate">{r.latest_tag}</span>
                            <button
                              type="button"
                              onClick={() => handleCopy(r.repo, r.latest_tag!)}
                              className="shrink-0 text-muted-foreground/60 hover:text-primary transition-colors"
                              aria-label={t('common.copyValue', {
                                value: formatArtifactReference(
                                  r.repo,
                                  r.latest_tag,
                                  snapshot.registryHost,
                                ),
                              })}
                              title={t('common.copyValue', {
                                value: formatArtifactReference(
                                  r.repo,
                                  r.latest_tag,
                                  snapshot.registryHost,
                                ),
                              })}
                            >
                              {copied ? (
                                <Check className="h-3.5 w-3.5 text-primary" />
                              ) : (
                                <Copy className="h-3.5 w-3.5" />
                              )}
                            </button>
                          </div>
                        ) : (
                          '-'
                        )}
                      </TableCell>
                      <TableCell className="px-4 text-right text-sm text-muted-foreground tabular-nums">
                        {r.tag_count}
                      </TableCell>
                      <TableCell className="px-4 text-right text-sm text-muted-foreground tabular-nums">
                        {formatBinarySize(r.size)}
                      </TableCell>
                      <TableCell className="px-4 text-sm text-muted-foreground tabular-nums">
                        {formatDateTime(r.created)}
                      </TableCell>
                      <TableCell
                        className="px-4 text-sm text-muted-foreground font-mono"
                        title={arch.title}
                      >
                        {arch.label}
                      </TableCell>
                    </TableRow>
                  );
                })}
            </TableBody>
          </Table>
        </div>
      )}

      {!snapshot.error && snapshot.total > 0 && (
        <div
          className={`flex flex-wrap items-center justify-between gap-3 text-sm transition-opacity ${
            refetching ? 'opacity-60 pointer-events-none' : ''
          }`}
        >
          <div className="text-muted-foreground">
            <Trans
              i18nKey="common.pagination.range"
              values={{
                from: currentPage * snapshot.pageSize + 1,
                to: Math.min((currentPage + 1) * snapshot.pageSize, snapshot.total),
                total: snapshot.total,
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
                disabled={currentPage === 0}
                aria-label={t('common.pagination.first')}
              >
                <ChevronsLeft className="h-4 w-4" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8"
                onClick={() => vm.setPage(currentPage - 1)}
                disabled={currentPage === 0}
                aria-label={t('common.pagination.previous')}
              >
                <ChevronLeft className="h-4 w-4" />
              </Button>
              <span className="px-2 text-muted-foreground">
                <Trans
                  i18nKey="common.pagination.page"
                  values={{ current: currentPage + 1, total: pageCount }}
                  components={{ strong: <span className="font-medium text-foreground" /> }}
                />
              </span>
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8"
                onClick={() => vm.setPage(currentPage + 1)}
                disabled={currentPage >= pageCount - 1}
                aria-label={t('common.pagination.next')}
              >
                <ChevronRight className="h-4 w-4" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8"
                onClick={() => vm.setPage(pageCount - 1)}
                disabled={currentPage >= pageCount - 1}
                aria-label={t('common.pagination.last')}
              >
                <ChevronsRight className="h-4 w-4" />
              </Button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
