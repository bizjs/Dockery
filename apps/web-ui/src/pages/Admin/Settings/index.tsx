import { Trans, useTranslation } from 'react-i18next';
import { Loader2, RefreshCw, Settings2, ShieldAlert } from 'lucide-react';
import { useViewModel } from 'bizify';
import { toast } from 'sonner';

import { SettingsViewModel } from './view-model';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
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

export default function SettingsPage() {
  const { t, i18n } = useTranslation();
  const vm = useViewModel(SettingsViewModel);
  const s = vm.useSnapshot();
  const policy = s.unknown ? null : s.policy;
  const enabled = policy?.prevent_tag_overwrite ?? false;
  const unavailable = s.loading || s.saving || !policy;
  const exclusionsUnavailable = unavailable || !enabled;
  const enabling = s.pendingValue === true;
  const savedExclusions = (policy?.overwrite_exclusions ?? []).join(', ');
  const exclusionsDirty = s.exclusionsDraft !== savedExclusions;
  const exclusionsError = s.error?.key === 'settings.error.invalidTag' || s.error?.key === 'settings.error.tooMany';

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-2xl font-bold">{t('userMenu.settings')}</h2>
        <p className="mt-1 text-sm text-muted-foreground">
          {t('settings.description')}
        </p>
      </div>

      <section className="space-y-3">
        <div>
          <h3 className="text-lg font-semibold">{t('settings.registry')}</h3>
          <p className="text-sm text-muted-foreground">{t('settings.registryDescription')}</p>
        </div>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Settings2 className="h-5 w-5" />
              {t('settings.protection')}
            </CardTitle>
            <CardDescription>
              {t('settings.protectionDescription')}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            {s.error && (
              <div className="flex items-start justify-between gap-4 rounded-md border border-destructive/50 bg-destructive/10 px-4 py-3 text-sm text-destructive">
                <span>
                  {s.error.key === 'settings.error.invalidTag'
                    ? t(s.error.key, { tag: s.error.tag })
                    : t(s.error.key)}
                </span>
                {!exclusionsError && (
                  <Button size="sm" variant="outline" onClick={() => vm.reload()} disabled={s.loading || s.saving}>
                    <RefreshCw className="mr-2 h-4 w-4" />
                    {t('settings.reloadPolicy')}
                  </Button>
                )}
              </div>
            )}

            <div className="flex items-center justify-between gap-6 rounded-md border px-4 py-4">
              <div className="space-y-1">
                <p className="font-medium">
                  {s.loading
                    ? t('settings.loadingPolicy')
                    : policy
                      ? t(enabled ? 'settings.enabled' : 'settings.disabled')
                      : t('settings.policyUnavailable')}
                </p>
                {policy && !s.loading && (
                  <>
                    <p className="text-sm text-muted-foreground">
                      {enabled
                        ? policy.overwrite_exclusions.length
                          ? t('settings.enabledWithExceptions', { tags: savedExclusions })
                          : t('settings.enabledWithoutExceptions')
                        : t('settings.disabledDescription')}
                    </p>
                    <p className="text-xs text-muted-foreground">
                      {policy.version === 0
                        ? t('settings.defaultVersion')
                        : t('settings.updated', {
                            date: new Date(policy.updated_at * 1000).toLocaleString(i18n.resolvedLanguage),
                            actor: policy.updated_by,
                            version: policy.version,
                          })}
                    </p>
                  </>
                )}
              </div>
              <div className="flex items-center gap-3">
                {(s.loading || s.saving) && <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />}
                {policy && !s.loading && (
                  <Switch
                    aria-label={t('settings.protection')}
                    checked={enabled}
                    disabled={unavailable || exclusionsDirty}
                    onCheckedChange={(checked) => vm.requestChange(checked)}
                  />
                )}
              </div>
            </div>

            <div className="space-y-3 rounded-md border px-4 py-4">
              <div className="space-y-1">
                <Label htmlFor="overwrite-exclusions">{t('settings.exceptions')}</Label>
                <p className="text-sm text-muted-foreground">
                  <Trans i18nKey="settings.exceptionsHelp" components={{ code: <code /> }} />
                </p>
              </div>
              <div className="flex flex-col gap-2 sm:flex-row">
                <Input
                  id="overwrite-exclusions"
                  aria-label={t('settings.exceptions')}
                  placeholder="latest, nightly"
                  value={s.exclusionsDraft}
                  disabled={exclusionsUnavailable}
                  onChange={(event) => vm.setExclusionsDraft(event.target.value)}
                />
                <Button
                  variant="outline"
                  disabled={exclusionsUnavailable || !exclusionsDirty}
                  onClick={() => vm.requestExclusionsChange()}
                >
                  {s.saving && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                  {t('settings.saveExceptions')}
                </Button>
              </div>
            </div>
          </CardContent>
        </Card>
      </section>

      <AlertDialog open={s.pendingValue !== null} onOpenChange={(open) => !open && vm.cancelChange()}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t(enabling ? 'settings.enableTitle' : 'settings.disableTitle')}
            </AlertDialogTitle>
            <AlertDialogDescription className="space-y-2">
              <span className="flex items-start gap-2">
                <ShieldAlert className="mt-0.5 h-4 w-4 flex-shrink-0" />
                <span>
                  {enabling
                    ? s.exclusionsDraft.trim()
                      ? t('settings.enableWithExceptions')
                      : t('settings.enableWithoutExceptions')
                    : t('settings.disableDescription')}
                </span>
              </span>
              <span className="block">{t('settings.immediate')}</span>
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={s.saving}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={async () => {
                const message = await vm.confirmChange();
                if (message) toast.success(i18n.t(message));
              }} disabled={s.saving}>
              {t(enabling ? 'settings.enable' : 'settings.disable')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog
        open={s.pendingExclusions !== null}
        onOpenChange={(open) => !open && vm.cancelExclusionsChange()}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t(s.pendingExclusions?.length ? 'settings.updateExceptionsTitle' : 'settings.clearExceptionsTitle')}
            </AlertDialogTitle>
            <AlertDialogDescription className="space-y-2">
              <span className="flex items-start gap-2">
                <ShieldAlert className="mt-0.5 h-4 w-4 flex-shrink-0" />
                <span>
                  {s.pendingExclusions?.length
                    ? t('settings.updateExceptionsDescription', { tags: s.pendingExclusions.join(', ') })
                    : t('settings.clearExceptionsDescription')}
                </span>
              </span>
              <span className="block">{t('settings.exactMatch')}</span>
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={s.saving}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={async () => {
                const message = await vm.confirmExclusionsChange();
                if (message) toast.success(i18n.t(message));
              }} disabled={s.saving}>
              {t('settings.saveExceptions')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
