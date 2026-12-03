import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import en from './locales/en.json';
import zhCN from './locales/zh-CN.json';

const storageKey = 'dockery.language';

type LocaleCatalog = { [key: string]: string | LocaleCatalog };

function translationPlaceholders(catalog: LocaleCatalog, prefix = ''): [string, string[]][] {
  return Object.entries(catalog).flatMap(([key, value]) => {
    const path = `${prefix}${key}`;
    if (typeof value !== 'string') return translationPlaceholders(value, `${path}.`);
    expect(value.trim(), path).not.toBe('');
    return [[path, (value.match(/{{.*?}}|<\/?\w+>/g) ?? []).sort()]];
  });
}

beforeEach(() => {
  window.localStorage.clear();
  vi.resetModules();
});

afterEach(() => {
  vi.restoreAllMocks();
});

it('keeps translation keys, interpolation, and rich-text placeholders in sync', () => {
  expect(Object.fromEntries(translationPlaceholders(zhCN)))
    .toEqual(Object.fromEntries(translationPlaceholders(en)));
});

it('uses the saved language on startup ahead of the browser preference', async () => {
  window.localStorage.setItem(storageKey, 'en');
  vi.spyOn(window.navigator, 'languages', 'get').mockReturnValue(['zh-CN']);

  await import('./i18n');

  expect(document.documentElement.lang).toBe('en');
});

it('uses the first supported browser language when the saved value is unsupported', async () => {
  window.localStorage.setItem(storageKey, 'fr');
  vi.spyOn(window.navigator, 'languages', 'get').mockReturnValue(['fr-FR', 'zh-Hans-SG', 'en-US']);

  await import('./i18n');

  expect(document.documentElement.lang).toBe('zh-CN');
  expect(window.localStorage.getItem(storageKey)).toBe('fr');
});

it('falls back to English when the browser languages are unsupported', async () => {
  vi.spyOn(window.navigator, 'languages', 'get').mockReturnValue(['de-DE', 'ja']);
  vi.spyOn(window.navigator, 'language', 'get').mockReturnValue('de-DE');

  await import('./i18n');

  expect(document.documentElement.lang).toBe('en');
  expect(window.localStorage.getItem(storageKey)).toBeNull();
});

it('still switches languages when localStorage is blocked', async () => {
  vi.spyOn(window.Storage.prototype, 'getItem').mockImplementation(() => {
    throw new DOMException('Storage is blocked', 'SecurityError');
  });
  vi.spyOn(window.Storage.prototype, 'setItem').mockImplementation(() => {
    throw new DOMException('Storage is blocked', 'SecurityError');
  });
  vi.spyOn(window.navigator, 'languages', 'get').mockReturnValue(['zh-CN']);

  const { changeLanguage } = await import('./i18n');

  expect(document.documentElement.lang).toBe('zh-CN');
  await changeLanguage('en');
  expect(document.documentElement.lang).toBe('en');
});
