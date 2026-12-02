import { ViewModelBase } from 'bizify';

import { ApiError } from '@/services/api';
import { settingsService, type RegistryPolicy } from '@/services/settings.service';

const tagPattern = /^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/;

type SettingsError =
  | { key: 'settings.error.invalidTag'; tag: string }
  | {
      key:
        | 'settings.error.tooMany'
        | 'settings.error.load'
        | 'settings.error.conflict'
        | 'settings.error.invalidPolicy'
        | 'settings.error.update'
        | 'settings.error.unknown';
    };

interface State {
  loading: boolean;
  saving: boolean;
  error: SettingsError | null;
  /** True when the last mutation result could not be confirmed by GET. */
  unknown: boolean;
  policy: RegistryPolicy | null;
  pendingValue: boolean | null;
  exclusionsDraft: string;
  pendingExclusions: string[] | null;
}

function exclusionsDraft(policy: RegistryPolicy): string {
  return policy.overwrite_exclusions.join(', ');
}

export class SettingsViewModel extends ViewModelBase<State> {
  protected $data(): State {
    return {
      loading: true,
      saving: false,
      error: null,
      unknown: false,
      policy: null,
      pendingValue: null,
      exclusionsDraft: '',
      pendingExclusions: null,
    };
  }

  protected onMount() {
    void this.reload();
  }

  requestChange(value: boolean) {
    if (this.data.loading || this.data.saving || !this.data.policy) return;
    this.data.pendingValue = value;
  }

  cancelChange() {
    if (!this.data.saving) this.data.pendingValue = null;
  }

  setExclusionsDraft(value: string) {
    if (!this.data.saving && this.data.policy?.prevent_tag_overwrite) {
      this.data.exclusionsDraft = value;
    }
  }

  requestExclusionsChange() {
    const policy = this.data.policy;
    if (this.data.loading || this.data.saving || !policy?.prevent_tag_overwrite) return;
    const tags = this.data.exclusionsDraft
      .split(/[,\n]/)
      .map((tag) => tag.trim())
      .filter(Boolean);
    if (tags.length > 128) {
      this.data.error = { key: 'settings.error.tooMany' };
      return;
    }
    const invalid = tags.find((tag) => !tagPattern.test(tag));
    if (invalid) {
      this.data.error = { key: 'settings.error.invalidTag', tag: invalid };
      return;
    }
    const normalized = [...new Set(tags)].sort();
    if (JSON.stringify(normalized) === JSON.stringify(policy.overwrite_exclusions)) {
      Object.assign(this.data, { exclusionsDraft: normalized.join(', '), error: null });
      return;
    }
    Object.assign(this.data, { pendingExclusions: normalized, error: null });
  }

  cancelExclusionsChange() {
    if (!this.data.saving) this.data.pendingExclusions = null;
  }

  async reload(): Promise<void> {
    Object.assign(this.data, { loading: true, error: null });
    try {
      const policy = await settingsService.getRegistryPolicy();
      Object.assign(this.data, {
        loading: false,
        policy,
        exclusionsDraft: exclusionsDraft(policy),
        unknown: false,
      });
    } catch {
      Object.assign(this.data, {
        loading: false,
        unknown: true,
        error: { key: 'settings.error.load' },
      });
    }
  }

  async confirmChange() {
    const policy = this.data.policy;
    const value = this.data.pendingValue;
    if (!policy || value === null || this.data.saving) return;

    if (await this.persistPolicy(value, [...policy.overwrite_exclusions])) {
      return value ? 'settings.toast.enabled' : 'settings.toast.disabled';
    }
  }

  async confirmExclusionsChange() {
    const policy = this.data.policy;
    const exclusions = this.data.pendingExclusions;
    if (!policy || exclusions === null || this.data.saving) return;
    if (await this.persistPolicy(policy.prevent_tag_overwrite, exclusions)) {
      return exclusions.length === 0 ? 'settings.toast.exceptionsCleared' : 'settings.toast.exceptionsUpdated';
    }
  }

  private async persistPolicy(
    preventTagOverwrite: boolean,
    overwriteExclusions: string[],
  ): Promise<boolean> {
    const policy = this.data.policy;
    if (!policy) return false;

    Object.assign(this.data, {
      saving: true,
      pendingValue: null,
      pendingExclusions: null,
      error: null,
    });
    try {
      const updated = await settingsService.updateRegistryPolicy(
        preventTagOverwrite,
        overwriteExclusions,
        policy.version,
      );
      Object.assign(this.data, {
        saving: false,
        policy: updated,
        exclusionsDraft: exclusionsDraft(updated),
        unknown: false,
      });
      return true;
    } catch (err) {
      const status = err instanceof ApiError ? err.status : undefined;
      // A timed-out or failed PATCH may still have reached the server. Always
      // reload the authoritative state instead of visually rolling back.
      try {
        const current = await settingsService.getRegistryPolicy();
        Object.assign(this.data, {
          saving: false,
          policy: current,
          exclusionsDraft: exclusionsDraft(current),
          unknown: false,
          error: {
            key: status === 409
              ? 'settings.error.conflict'
              : status === 422
                ? 'settings.error.invalidPolicy'
                : 'settings.error.update',
          },
        });
      } catch {
        Object.assign(this.data, {
          saving: false,
          unknown: true,
          error: { key: 'settings.error.unknown' },
        });
      }
      return false;
    }
  }
}
