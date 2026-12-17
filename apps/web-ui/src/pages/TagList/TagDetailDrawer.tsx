/**
 * TagDetailDrawer Component
 * Drawer to display detailed information about a Docker image tag
 */

import { useTranslation } from 'react-i18next';
import { Sheet, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { LocalizedSheetContent } from '@/components/common/LocalizedDialogContent';
import { Button } from '@/components/ui/button';
import { formatBinarySize } from '@/utils';
import { Copy, Check } from 'lucide-react';
import { useState } from 'react';
import { copyText } from '@bizjs/biz-utils';
import { toast } from 'sonner';
import type { ImageInfo } from '@/services/registry.service';
import { ArtifactBadge } from '@/components/common/ArtifactIcon';
import {
  formatPullCommand,
  normalizeArtifactKind,
} from '@/components/common/artifact-helpers';
import { formatPlatform, isRunnablePlatform } from './platforms';

interface TagDetailDrawerProps {
  open: boolean;
  onClose: () => void;
  tagInfo: ImageInfo | null;
  imageName: string;
  registryHost?: string;
}

export function TagDetailDrawer({
  open,
  onClose,
  tagInfo,
  imageName,
  registryHost,
}: TagDetailDrawerProps) {
  const { t, i18n } = useTranslation();
  const [copiedField, setCopiedField] = useState<string | null>(null);

  if (!tagInfo) {
    return null;
  }

  const copyToClipboard = async (text: string, field: string, fieldName: string) => {
    // biz-utils falls back to the legacy copy command outside secure contexts.
    try {
      await copyText(text);
      setCopiedField(field);
      toast.success(i18n.t('common.copied', { value: fieldName }));
      setTimeout(() => setCopiedField(null), 2000);
    } catch {
      toast.error(i18n.t('common.copyFailed'));
    }
  };

  const artifactKind = normalizeArtifactKind(tagInfo.artifactKind);
  const pullCommand = formatPullCommand({
    repo: imageName,
    tag: tagInfo.tag,
    kind: artifactKind,
    registryHost,
  });
  const runnablePlatforms = (tagInfo.platforms ?? []).filter(isRunnablePlatform);
  const isMultiArch = runnablePlatforms.length > 0;

  return (
    <Sheet open={open} onOpenChange={onClose}>
      <LocalizedSheetContent closeLabel={t('common.close')} className="w-full sm:max-w-4xl flex flex-col p-0">
        <SheetHeader className="px-6 pr-14 py-4 border-b sticky top-0 bg-background z-10">
          <div className="flex flex-wrap items-center gap-2.5">
            <SheetTitle className="break-all">
              {t('tagDetails.title', { reference: `${imageName}:${tagInfo.tag}` })}
            </SheetTitle>
            <ArtifactBadge kind={artifactKind} rawType={tagInfo.artifactType} />
          </div>
          <SheetDescription className="sr-only">{t('tagDetails.description')}</SheetDescription>
        </SheetHeader>

        <div className="flex-1 overflow-y-auto px-6 py-6 space-y-6">
          {/* Pull Command */}
          <div className="space-y-2">
            <label className="text-sm font-medium text-muted-foreground">{t('tagDetails.pullCommand')}</label>
            <div className="flex items-center gap-2">
              <code className="flex-1 px-3 py-2 bg-muted rounded-md text-sm font-mono break-all">{pullCommand}</code>
              <Button variant="ghost" size="sm" aria-label={t('common.copyValue', { value: t('tagDetails.pullCommand') })}
                onClick={() => copyToClipboard(pullCommand, 'pullCommand', i18n.t('tagDetails.pullCommand'))}>
                {copiedField === 'pullCommand' ? (
                  <Check className="h-4 w-4 text-green-500" />
                ) : (
                  <Copy className="h-4 w-4" />
                )}
              </Button>
            </div>
          </div>

          {/* Platforms (multi-arch only; BuildKit attestation entries are filtered out) */}
          {isMultiArch && (
            <div className="space-y-2">
              <label className="text-sm font-medium text-muted-foreground">
                {t('tagDetails.platforms', { count: runnablePlatforms.length })}
              </label>
              <div className="border rounded-md divide-y">
                {runnablePlatforms.map((p) => (
                  <div
                    key={p.digest || formatPlatform(p)}
                    className="grid grid-cols-[auto_1fr_auto] items-center gap-3 px-3 py-2 text-sm"
                  >
                    <span className="font-medium">{formatPlatform(p)}</span>
                    <code className="text-xs font-mono text-muted-foreground truncate">
                      {p.digest || '—'}
                    </code>
                    <div className="flex items-center gap-1">
                      <span className="text-xs text-muted-foreground">
                        {formatBinarySize(p.size)}
                      </span>
                      {p.digest && (
                        <Button
                          variant="ghost"
                          size="sm"
                          className="h-6 w-6 p-0"
                          aria-label={t('common.copyValue', {
                            value: t('tagDetails.platformDigest', { platform: formatPlatform(p) }),
                          })}
                          onClick={() => copyToClipboard(
                            p.digest,
                            `platform:${p.digest}`,
                            i18n.t('tagDetails.platformDigest', { platform: formatPlatform(p) }),
                          )}
                        >
                          {copiedField === `platform:${p.digest}` ? (
                            <Check className="h-3 w-3 text-green-500" />
                          ) : (
                            <Copy className="h-3 w-3" />
                          )}
                        </Button>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          {/* Grid layout for small fields */}
          <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
            {/* Created Date */}
            {tagInfo.created && (
              <div className="space-y-2">
                <label className="text-sm font-medium text-muted-foreground">{t('common.created')}</label>
                <div className="px-3 py-2 bg-muted rounded-md text-sm">
                  {new Date(tagInfo.created).toLocaleString(i18n.resolvedLanguage)}
                </div>
              </div>
            )}

            {/* OS */}
            {tagInfo.os && (
              <div className="space-y-2">
                <label className="text-sm font-medium text-muted-foreground">{t('tagDetails.os')}</label>
                <div className="px-3 py-2 bg-muted rounded-md text-sm">{tagInfo.os}</div>
              </div>
            )}

            {/* Architecture */}
            {tagInfo.architecture && (
              <div className="space-y-2">
                <label className="text-sm font-medium text-muted-foreground">{t('common.architecture')}</label>
                <div className="px-3 py-2 bg-muted rounded-md text-sm">{tagInfo.architecture}</div>
              </div>
            )}

            {/* Working Dir */}
            {tagInfo.workingDir && (
              <div className="space-y-2">
                <label className="text-sm font-medium text-muted-foreground">{t('tagDetails.workingDir')}</label>
                <div className="px-3 py-2 bg-muted rounded-md text-sm font-mono">{tagInfo.workingDir}</div>
              </div>
            )}

            {/* Exposed Ports */}
            {tagInfo.exposedPorts && tagInfo.exposedPorts.length > 0 && (
              <div className="space-y-2">
                <label className="text-sm font-medium text-muted-foreground">{t('tagDetails.ports')}</label>
                <div className="px-3 py-2 bg-muted rounded-md text-sm">{tagInfo.exposedPorts.join(', ')}</div>
              </div>
            )}

            {/* Layers — hidden for multi-arch: layers live on each child manifest */}
            {!isMultiArch && (
              <div className="space-y-2">
                <label className="text-sm font-medium text-muted-foreground">{t('tagDetails.layers')}</label>
                <div className="px-3 py-2 bg-muted rounded-md text-sm">
                  {t('tagDetails.layerCount', { count: tagInfo.layers })}
                </div>
              </div>
            )}

            {/* Size */}
            <div className={`space-y-2 ${isMultiArch ? 'md:col-span-3' : 'md:col-span-2'}`}>
              <label className="text-sm font-medium text-muted-foreground">
                {isMultiArch ? t('tagDetails.totalSize') : t('common.size')}
              </label>
              <div className="px-3 py-2 bg-muted rounded-md text-sm">
                {formatBinarySize(tagInfo.size)}
                <span className="text-muted-foreground ml-2">
                  ({t('tagDetails.bytes', { count: tagInfo.size })})
                </span>
              </div>
            </div>
          </div>

          {/* Artifact Media Type (shown for non-image OCI artifacts when raw type is available) */}
          {artifactKind !== 'image' && tagInfo.artifactType && (
            <div className="space-y-2">
              <label className="text-sm font-medium text-muted-foreground">
                {t('tagDetails.artifactType')}
              </label>
              <div className="flex items-center gap-2">
                <code className="flex-1 px-3 py-2 bg-muted rounded-md text-sm font-mono break-all">
                  {tagInfo.artifactType}
                </code>
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={t('common.copyValue', { value: t('tagDetails.artifactType') })}
                  onClick={() =>
                    copyToClipboard(
                      tagInfo.artifactType!,
                      'artifactType',
                      i18n.t('tagDetails.artifactType'),
                    )
                  }
                >
                  {copiedField === 'artifactType' ? (
                    <Check className="h-4 w-4 text-green-500" />
                  ) : (
                    <Copy className="h-4 w-4" />
                  )}
                </Button>
              </div>
            </div>
          )}

          {/* ID */}
          {tagInfo.id && (
            <div className="space-y-2">
              <label className="text-sm font-medium text-muted-foreground">ID</label>
              <div className="flex items-center gap-2">
                <code className="flex-1 px-3 py-2 bg-muted rounded-md text-sm font-mono break-all">{tagInfo.id}</code>
                <Button variant="ghost" size="sm" aria-label={t('common.copyValue', { value: 'ID' })}
                  onClick={() => copyToClipboard(tagInfo.id!, 'id', 'ID')}>
                  {copiedField === 'id' ? <Check className="h-4 w-4 text-green-500" /> : <Copy className="h-4 w-4" />}
                </Button>
              </div>
            </div>
          )}

          {/* Cmd */}
          {tagInfo.cmd && tagInfo.cmd.length > 0 && (
            <div className="space-y-2">
              <label className="text-sm font-medium text-muted-foreground">{t('tagDetails.command')}</label>
              <div className="px-3 py-2 bg-muted rounded-md text-sm">{tagInfo.cmd.join(' ')}</div>
            </div>
          )}

          {/* Env */}
          {tagInfo.env && tagInfo.env.length > 0 && (
            <div className="space-y-2">
              <label className="text-sm font-medium text-muted-foreground">{t('tagDetails.environment')}</label>
              <div className="px-3 py-2 bg-muted rounded-md text-sm space-y-1">
                {tagInfo.env.map((envVar, index) => (
                  <div key={index} className="font-mono text-xs">
                    {envVar}
                  </div>
                ))}
              </div>
            </div>
          )}

          {/* Labels */}
          {tagInfo.labels && Object.keys(tagInfo.labels).length > 0 && (
            <div className="space-y-2">
              <label className="text-sm font-medium text-muted-foreground">{t('tagDetails.labels')}</label>
              <div className="px-3 py-2 bg-muted rounded-md text-sm space-y-1">
                {Object.entries(tagInfo.labels).map(([key, value]) => (
                  <div key={key} className="font-mono text-xs">
                    <span className="text-primary">{key}</span>: {value}
                  </div>
                ))}
              </div>
            </div>
          )}

          {/* Digest */}
          <div className="space-y-2">
            <label className="text-sm font-medium text-muted-foreground">{t('common.digest')}</label>
            <div className="flex items-center gap-2">
              <code className="flex-1 px-3 py-2 bg-muted rounded-md text-sm font-mono break-all">
                {tagInfo.digest || t('tagDetails.noDigest')}
              </code>
              {tagInfo.digest && (
                <Button variant="ghost" size="sm" aria-label={t('common.copyValue', { value: t('common.digest') })}
                  onClick={() => copyToClipboard(tagInfo.digest, 'digest', i18n.t('common.digest'))}>
                  {copiedField === 'digest' ? (
                    <Check className="h-4 w-4 text-green-500" />
                  ) : (
                    <Copy className="h-4 w-4" />
                  )}
                </Button>
              )}
            </div>
          </div>

          {/* History */}
          {tagInfo.history && tagInfo.history.length > 0 && (
            <div className="space-y-2">
              <label className="text-sm font-medium text-muted-foreground">{t('tagDetails.history')}</label>
              <div className="space-y-3">
                {tagInfo.history.map((item, index) => (
                  <div key={index} className="border rounded-md p-3 bg-muted/50 space-y-2">
                    {item.created && (
                      <div className="text-xs">
                        <span className="font-medium">{t('common.created')}</span>{' '}
                        {new Date(item.created).toLocaleString(i18n.resolvedLanguage)}
                      </div>
                    )}
                    {item.created_by && (
                      <div className="text-xs">
                        <span className="font-medium">{t('tagDetails.buildCommand')}</span>{' '}
                        <code className="text-xs break-all">{item.created_by}</code>
                      </div>
                    )}
                    {item.size !== undefined && item.size > 0 && (
                      <div className="text-xs">
                        <span className="font-medium">{t('common.size')}</span> {formatBinarySize(item.size)}
                      </div>
                    )}
                    {item.id && (
                      <div className="text-xs">
                        <span className="font-medium">ID:</span> <code className="text-xs break-all">{item.id}</code>
                      </div>
                    )}
                    {item.comment && (
                      <div className="text-xs">
                        <span className="font-medium">{t('tagDetails.comment')}</span> {item.comment}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      </LocalizedSheetContent>
    </Sheet>
  );
}
