import type { TFunction } from 'i18next';
import { Trans, useTranslation } from 'react-i18next';
import { AlertTriangle, Loader2, Trash2 } from 'lucide-react';

import { useViewModel } from 'bizify';
import { MaintenanceViewModel } from './view-model';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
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

function formatDuration(ms: number, t: TFunction): string {
  if (ms < 1000) return t('maintenance.duration.ms', { value: ms });
  if (ms < 60_000) return t('maintenance.duration.seconds', { value: ms / 1000 });
  const totalSeconds = Math.round(ms / 1000);
  return t('maintenance.duration.minutes', {
    minutes: Math.floor(totalSeconds / 60),
    seconds: totalSeconds % 60,
  });
}

export default function MaintenancePage() {
  const { t } = useTranslation();
  const vm = useViewModel(MaintenanceViewModel);
  const s = vm.useSnapshot();

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-2xl font-bold">{t('userMenu.maintenance')}</h2>
        <p className="text-sm text-muted-foreground mt-1">
          {t('maintenance.description')}
        </p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Trash2 className="h-5 w-5" />
            {t('maintenance.gc')}
          </CardTitle>
          <CardDescription>
            {t('maintenance.gcDescription')}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex items-start gap-3 rounded-md border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-sm">
            <AlertTriangle className="h-5 w-5 flex-shrink-0 text-amber-600 mt-0.5" />
            <div className="space-y-1">
              <p className="font-medium">{t('maintenance.offline')}</p>
              <p className="text-muted-foreground">
                <Trans
                  i18nKey="maintenance.command"
                  components={{ command: <code className="font-mono text-xs" /> }}
                />
              </p>
            </div>
          </div>

          {s.error && (
            <div className="rounded-md border border-destructive/50 bg-destructive/10 px-4 py-3 text-sm text-destructive">
              {t(s.error)}
            </div>
          )}

          {s.lastResult && !s.running && (
            <div
              className={`rounded-md border px-4 py-3 text-sm ${
                s.lastResult.success
                  ? 'border-emerald-500/40 bg-emerald-500/10'
                  : 'border-destructive/50 bg-destructive/10'
              }`}
            >
              <p
                className={`font-medium ${
                  s.lastResult.success
                    ? 'text-emerald-700 dark:text-emerald-400'
                    : 'text-destructive'
                }`}
              >
                {t(s.lastResult.success ? 'maintenance.completed' : 'maintenance.failed', {
                  duration: formatDuration(s.lastResult.duration_ms, t),
                })}
              </p>
              {s.lastResult.error && (
                <p className="mt-1 text-xs text-destructive font-mono break-all">
                  {s.lastResult.error}
                </p>
              )}
              {s.lastResult.output_tail && (
                <pre className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-all rounded bg-muted px-3 py-2 text-xs font-mono text-foreground">
                  {s.lastResult.output_tail}
                </pre>
              )}
            </div>
          )}

          <div>
            <Button onClick={() => vm.openConfirm()} disabled={s.running} variant="destructive">
              {s.running ? (
                <>
                  <Loader2 className="h-4 w-4 mr-2 animate-spin" />
                  {t('maintenance.running')}
                </>
              ) : (
                <>
                  <Trash2 className="h-4 w-4 mr-2" />
                  {t('maintenance.run')}
                </>
              )}
            </Button>
            {s.running && (
              <p className="mt-2 text-xs text-muted-foreground">
                {t('maintenance.wait')}
              </p>
            )}
          </div>
        </CardContent>
      </Card>

      <AlertDialog open={s.confirmOpen} onOpenChange={(open) => !open && vm.closeConfirm()}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('maintenance.confirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('maintenance.confirmDescription')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => vm.triggerGC()} className="bg-destructive hover:bg-destructive/90">
              {t('maintenance.confirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
