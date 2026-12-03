import { Trans, useTranslation } from 'react-i18next';
import type React from 'react';
import { ChevronDown, ChevronLeft, ChevronRight, RefreshCw } from 'lucide-react';

import { useViewModel } from 'bizify';
import { AuditViewModel } from './view-model';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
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
import { AUDIT_ACTIONS, type AuditAction } from '@/services/audit.service';

function isAuditAction(action: string): action is AuditAction {
  return AUDIT_ACTIONS.some((known) => known === action);
}

const LIMIT_OPTIONS = [25, 50, 100, 200] as const;
const ANY_ACTION = '__any__';

export default function AuditPage() {
  const { t } = useTranslation();
  const vm = useViewModel(AuditViewModel);
  const s = vm.useSnapshot();

  async function onSubmit(e: React.SubmitEvent) {
    e.preventDefault();
    await vm.applyFilters();
  }

  const hasFilters = Object.values(s.applied).some(Boolean);
  const start = s.offset + 1;
  const end = s.offset + s.items.length;

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between gap-4">
        <div>
          <h2 className="text-2xl font-bold">{t('userMenu.auditLog')}</h2>
          <p className="text-sm text-muted-foreground mt-1">
            {t('audit.description')}
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={() => vm.reload()} disabled={s.loading}>
          <RefreshCw className={`h-4 w-4 mr-2 ${s.loading ? 'animate-spin' : ''}`} />
          {t('common.refresh')}
        </Button>
      </div>

      {/* Filters */}
      <form
        onSubmit={onSubmit}
        className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-5 gap-3 rounded-md border p-4"
      >
        <div className="space-y-1">
          <Label htmlFor="audit-actor" className="text-xs">{t('audit.actor')}</Label>
          <Input
            id="audit-actor"
            placeholder={t('audit.actorSearch')}
            value={s.form.actor}
            onChange={(e) => vm.setField('actor', e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="audit-action" className="text-xs">{t('audit.action')}</Label>
          <Select
            value={s.form.action || ANY_ACTION}
            onValueChange={(v) =>
              vm.setField('action', v === ANY_ACTION ? '' : (v as AuditAction))
            }
          >
            <SelectTrigger id="audit-action" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent position="popper">
              <SelectItem value={ANY_ACTION}>{t('audit.anyAction')}</SelectItem>
              {AUDIT_ACTIONS.map((a) => (
                <SelectItem key={a} value={a}>
                  {t(`audit.events.${a}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="space-y-1">
          <Label htmlFor="audit-since" className="text-xs">{t('audit.since')}</Label>
          <Input
            id="audit-since"
            type="datetime-local"
            value={s.form.since}
            onChange={(e) => vm.setField('since', e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="audit-until" className="text-xs">{t('audit.until')}</Label>
          <Input
            id="audit-until"
            type="datetime-local"
            value={s.form.until}
            onChange={(e) => vm.setField('until', e.target.value)}
          />
        </div>
        <div className="flex items-end gap-2">
          <Button type="submit" disabled={s.loading} className="flex-1">
            {t('audit.apply')}
          </Button>
          <Button
            type="button"
            variant="ghost"
            onClick={() => vm.clearFilters()}
            disabled={s.loading}
          >
            {t('audit.clear')}
          </Button>
        </div>
      </form>

      {s.error && (
        <div className="rounded-md border border-destructive/50 bg-destructive/10 px-4 py-3 text-sm text-destructive">
          {t(s.error)}
        </div>
      )}

      {/* Table */}
      <div className="rounded-md border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-44">{t('audit.timestamp')}</TableHead>
              <TableHead className="w-32">{t('audit.actor')}</TableHead>
              <TableHead className="w-48">{t('audit.action')}</TableHead>
              <TableHead>{t('audit.target')}</TableHead>
              <TableHead className="w-32">{t('audit.clientIp')}</TableHead>
              <TableHead className="w-10"></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {s.loading && s.items.length === 0 && (
              <TableRow>
                <TableCell colSpan={6} className="text-center py-8 text-muted-foreground">
                  {t('common.loading')}
                </TableCell>
              </TableRow>
            )}
            {!s.loading && !s.error && s.items.length === 0 && (
              <TableRow>
                <TableCell colSpan={6} className="text-center py-8 text-muted-foreground">
                  {t(hasFilters ? 'audit.noMatches' : 'audit.empty')}
                </TableCell>
              </TableRow>
            )}
            {s.items.map((e) => {
              const isExpanded = s.expanded.has(e.id);
              const hasDetail = (e.detail && Object.keys(e.detail).length > 0) || e.scope;
              return (
                <Row
                  key={e.id}
                  entry={e}
                  isExpanded={isExpanded}
                  hasDetail={!!hasDetail}
                  onToggle={() => vm.toggleExpand(e.id)}
                />
              );
            })}
          </TableBody>
        </Table>
      </div>

      {/* Pagination */}
      <div className="flex items-center justify-between gap-4 flex-wrap">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          {!s.loading && !s.error && (s.items.length > 0 || s.total === 0) && (
            <>
              <span>
                {s.items.length > 0 ? (
                  <Trans i18nKey="common.pagination.range" values={{ from: start, to: end, total: s.total }} />
                ) : (
                  t('audit.entriesEmpty')
                )}
              </span>
              <span aria-hidden="true">•</span>
            </>
          )}
          <Label htmlFor="audit-limit" className="text-xs">{t('common.pagination.rowsPerPage')}</Label>
          <Select value={String(s.limit)} onValueChange={(v) => vm.setLimit(Number(v))}>
            <SelectTrigger id="audit-limit" className="h-8 w-20">
              <SelectValue />
            </SelectTrigger>
            <SelectContent position="popper">
              {LIMIT_OPTIONS.map((n) => (
                <SelectItem key={n} value={String(n)}>
                  {n}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => vm.prevPage()}
            disabled={s.loading || s.offset === 0}
          >
            <ChevronLeft className="h-4 w-4 mr-1" />
            {t('common.pagination.previous')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={() => vm.nextPage()}
            disabled={s.loading || s.offset + s.limit >= s.total}
          >
            {t('common.pagination.next')}
            <ChevronRight className="h-4 w-4 ml-1" />
          </Button>
        </div>
      </div>
    </div>
  );
}

interface RowProps {
  entry: import('@/services/audit.service').AuditEntry;
  isExpanded: boolean;
  hasDetail: boolean;
  onToggle: () => void;
}

function Row({ entry, isExpanded, hasDetail, onToggle }: RowProps) {
  const { t, i18n } = useTranslation();
  const actionLabel = entry.action === 'gc.completed' && !entry.success
    ? t('audit.gcFailed')
    : isAuditAction(entry.action)
      ? t(`audit.events.${entry.action}`)
      : entry.action;
  const badgeClass = entry.success
    ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400 border-emerald-500/30'
    : 'bg-destructive/10 text-destructive border-destructive/30';
  return (
    <>
      <TableRow className={hasDetail ? 'cursor-pointer' : undefined} onClick={hasDetail ? onToggle : undefined}>
        <TableCell className="text-xs text-muted-foreground">
          {new Date(entry.ts * 1000).toLocaleString(i18n.resolvedLanguage)}
        </TableCell>
        <TableCell className="font-medium">{entry.actor}</TableCell>
        <TableCell>
          <span
            className={`inline-flex items-center rounded-full border px-2 py-0.5 text-xs ${badgeClass}`}
            title={entry.action}
          >
            {actionLabel}
          </span>
        </TableCell>
        <TableCell className="text-xs font-mono text-muted-foreground">
          {entry.target || '—'}
        </TableCell>
        <TableCell className="text-xs text-muted-foreground">{entry.client_ip || '—'}</TableCell>
        <TableCell className="text-right">
          {hasDetail && (
            <ChevronDown
              className={`h-4 w-4 text-muted-foreground transition-transform ${
                isExpanded ? 'rotate-180' : ''
              }`}
            />
          )}
        </TableCell>
      </TableRow>
      {isExpanded && hasDetail && (
        <TableRow>
          <TableCell colSpan={6} className="bg-muted/30">
            <div className="space-y-2 py-2">
              {entry.scope && (
                <div className="text-xs">
                  <span className="font-semibold">{t('audit.scope')}</span>
                  <code className="ml-1 font-mono">{entry.scope}</code>
                </div>
              )}
              {entry.detail && Object.keys(entry.detail).length > 0 && (
                <pre className="whitespace-pre-wrap break-all rounded bg-background px-3 py-2 text-xs font-mono border">
                  {JSON.stringify(entry.detail, null, 2)}
                </pre>
              )}
            </div>
          </TableCell>
        </TableRow>
      )}
    </>
  );
}
