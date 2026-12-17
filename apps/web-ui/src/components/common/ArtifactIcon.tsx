/**
 * ArtifactIcon & ArtifactBadge components:
 *   - `ArtifactIcon` renders one of 4 compact list icons (`image`, `helm`,
 *     `security`, `artifact`) with a 7-category localized tooltip.
 *   - `ArtifactBadge` renders a 7-category detail pill for `TagDetailDrawer`.
 */

import { Container, Package, ShieldCheck, ShipWheel } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/utils';
import {
  getArtifactIconGroup,
  normalizeArtifactKind,
  type ArtifactIconGroup,
} from './artifact-helpers';

const GROUP_STYLES: Record<
  ArtifactIconGroup,
  {
    Icon: typeof Container;
    iconClass: string;
    badgeClass: string;
  }
> = {
  image: {
    Icon: Container,
    iconClass: 'text-primary',
    badgeClass: 'bg-primary/10 text-primary border-primary/20',
  },
  helm: {
    Icon: ShipWheel,
    iconClass: 'text-indigo-500 dark:text-indigo-400',
    badgeClass:
      'bg-indigo-500/10 text-indigo-600 dark:text-indigo-300 border-indigo-500/20',
  },
  security: {
    Icon: ShieldCheck,
    iconClass: 'text-emerald-600 dark:text-emerald-400',
    badgeClass:
      'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/20',
  },
  artifact: {
    Icon: Package,
    iconClass: 'text-violet-600 dark:text-violet-400',
    badgeClass:
      'bg-violet-500/10 text-violet-700 dark:text-violet-300 border-violet-500/20',
  },
};

interface ArtifactIconProps {
  kind?: string | null;
  rawType?: string;
  className?: string;
  /** Attach a hover title showing the 7-way label (+ raw mediaType when non-standard). */
  showTooltip?: boolean;
}

export function ArtifactIcon({
  kind,
  rawType,
  className,
  showTooltip = true,
}: ArtifactIconProps) {
  const { t } = useTranslation();
  const normalized = normalizeArtifactKind(kind);
  const group = getArtifactIconGroup(normalized);
  const { Icon, iconClass } = GROUP_STYLES[group];

  const label = t(`artifact.kind.${normalized}`);
  const tooltip = showTooltip
    ? rawType && normalized !== 'image'
      ? `${label} (${rawType})`
      : label
    : undefined;

  return (
    <span
      title={tooltip}
      className="inline-flex items-center justify-center shrink-0"
      data-artifact-group={group}
      data-artifact-kind={normalized}
    >
      <Icon aria-hidden="true" className={cn('h-4 w-4 shrink-0', iconClass, className)} />
    </span>
  );
}

interface ArtifactBadgeProps {
  kind?: string | null;
  rawType?: string;
  className?: string;
}

export function ArtifactBadge({ kind, rawType, className }: ArtifactBadgeProps) {
  const { t } = useTranslation();
  const normalized = normalizeArtifactKind(kind);
  const group = getArtifactIconGroup(normalized);
  const { Icon, badgeClass } = GROUP_STYLES[group];
  const label = t(`artifact.kind.${normalized}`);

  return (
    <span
      title={rawType || label}
      data-artifact-kind={normalized}
      className={cn(
        'inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs font-medium shrink-0',
        badgeClass,
        className,
      )}
    >
      <Icon aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />
      <span>{label}</span>
    </span>
  );
}
