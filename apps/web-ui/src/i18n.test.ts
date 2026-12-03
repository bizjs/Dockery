import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import en from './locales/en.json';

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

it('checks keys, plural forms, and placeholders for every configured language', async () => {
  const { locales } = await import('./i18n');
  const expected = Object.fromEntries(translationPlaceholders(en));
  const pluralKeys = Object.keys(expected).filter((key) => key.endsWith('_other'));
  expect(new Set(locales.map(({ code }) => code)).size).toBe(locales.length);
  for (const { code, translation } of locales) {
    const actual = Object.fromEntries(translationPlaceholders(translation));
    expect(actual, code).toMatchObject(expected);
    const { pluralCategories } = new Intl.PluralRules(code).resolvedOptions();
    for (const key of pluralKeys) {
      for (const category of pluralCategories) {
        const variant = key.replace(/_other$/, `_${category}`);
        expect(actual[variant], `${code}.${variant}`).toEqual(expected[variant] ?? expected[key]);
      }
    }
  }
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

it('uses Russian for a Russian browser locale and applies its plural rules', async () => {
  vi.spyOn(window.navigator, 'languages', 'get').mockReturnValue(['ru-RU']);
  await import('./i18n');
  const { getI18n } = await import('react-i18next');
  const i18n = getI18n();

  expect(document.documentElement.lang).toBe('ru');
  expect([1, 2, 5, 21].map((count) => i18n.t('catalog.count', { count }))).toEqual([
    'Доступен 1 образ',
    'Доступно 2 образа',
    'Доступно 5 образов',
    'Доступен 21 образ',
  ]);
  expect(i18n.t('tagDetails.bytes', { count: 1.5 })).toBe('1,5 байта');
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
