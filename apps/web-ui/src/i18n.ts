import { createInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';
import en from './locales/en.json';
import zhCN from './locales/zh-CN.json';
import ru from './locales/ru.json';

export const locales = [
  { code: 'en', label: 'English', translation: en },
  { code: 'zh-CN', label: '简体中文', translation: zhCN },
  { code: 'ru', label: 'Русский', translation: ru },
] as const satisfies readonly { code: string; label: string; translation: typeof en }[];

type Language = (typeof locales)[number]['code'];

const languageStorageKey = 'dockery.language';
const fallbackLanguage: Language = 'en';
const resources = Object.fromEntries(locales.map(({ code, translation }) => [code, { translation }]));

function readSavedLanguage(): string | null {
  try {
    return window.localStorage.getItem(languageStorageKey);
  } catch {
    return null;
  }
}

function getInitialLanguage(): Language {
  const { languages, language } = window.navigator;
  for (const preference of [readSavedLanguage(), ...languages, language]) {
    if (!preference) continue;
    const requested = preference.toLowerCase();
    const base = requested.split('-')[0];
    const match = locales.find(({ code }) => code.toLowerCase() === requested)
      ?? locales.find(({ code }) => code.split('-')[0] === base);
    if (match) return match.code;
  }
  return fallbackLanguage;
}

const i18n = createInstance();

i18n.on('languageChanged', (language) => {
  document.documentElement.lang = language;
});

void i18n.use(initReactI18next).init({
  lng: getInitialLanguage(),
  fallbackLng: fallbackLanguage,
  supportedLngs: locales.map(({ code }) => code),
  resources,
  initAsync: false,
  interpolation: { escapeValue: false },
});

export async function changeLanguage(language: Language) {
  await i18n.changeLanguage(language);
  try {
    window.localStorage.setItem(languageStorageKey, language);
  } catch {
    // The language still applies for this session when storage is unavailable.
  }
}
