import i18next, { type i18n as I18nInstance, type TFunction } from "i18next";
import LanguageDetector from "i18next-browser-languagedetector";
import { initReactI18next } from "react-i18next";
import zh from "./locales/zh.json";
import en from "./locales/en.json";
import ja from "./locales/ja.json";

export const SUPPORTED_LANGS = ["zh", "en", "ja"] as const;
export type Lang = (typeof SUPPORTED_LANGS)[number];

export const DEFAULT_LANG: Lang = "zh";
export const LANG_STORAGE_KEY = "mediakit_lang_v1";

export const resources = {
  zh: { translation: zh },
  en: { translation: en },
  ja: { translation: ja }
} as const;

export function isSupportedLang(value: string | undefined | null): value is Lang {
  return value === "zh" || value === "en" || value === "ja";
}

export function normalizeLang(raw: string | undefined | null, fallback: Lang = "en"): Lang {
  if (!raw) return fallback;
  const lower = raw.toLowerCase();
  if (lower.startsWith("zh")) return "zh";
  if (lower.startsWith("ja")) return "ja";
  if (lower.startsWith("en")) return "en";
  return fallback;
}

export function htmlLangCode(lang: Lang): string {
  if (lang === "zh") return "zh-CN";
  if (lang === "ja") return "ja";
  return "en";
}

export function hreflangCode(lang: Lang): string {
  if (lang === "zh") return "zh-Hans";
  if (lang === "ja") return "ja";
  return "en";
}

export function ogLocaleCode(lang: Lang): string {
  if (lang === "zh") return "zh_CN";
  if (lang === "ja") return "ja_JP";
  return "en_US";
}

/**
 * Creates a fresh, synchronous i18next instance for SSR prerendering so concurrent
 * route renders never share mutable language state.
 */
export function createSsrI18n(lang: Lang): I18nInstance {
  const instance = i18next.createInstance();
  void instance.use(initReactI18next).init({
    resources,
    lng: lang,
    fallbackLng: "en",
    supportedLngs: [...SUPPORTED_LANGS],
    interpolation: { escapeValue: false },
    initAsync: false
  });
  return instance;
}

/**
 * Initializes the singleton browser i18next instance.
 * Accepts an explicit initial language so hydration matches prerendered HTML cleanly.
 */
export function initClientI18n(initialLang: Lang): I18nInstance {
  if (!i18next.isInitialized) {
    void i18next
      .use(LanguageDetector)
      .use(initReactI18next)
      .init({
        resources,
        lng: initialLang,
        fallbackLng: "en",
        supportedLngs: [...SUPPORTED_LANGS],
        load: "languageOnly",
        nonExplicitSupportedLngs: true,
        interpolation: { escapeValue: false },
        detection: {
          order: ["localStorage", "navigator"],
          lookupLocalStorage: LANG_STORAGE_KEY,
          caches: ["localStorage"]
        }
      });
  } else if (i18next.resolvedLanguage !== initialLang) {
    void i18next.changeLanguage(initialLang);
  }
  return i18next;
}

export function detectPreferredBrowserLang(): Lang {
  if (typeof window === "undefined") return DEFAULT_LANG;
  try {
    const saved = localStorage.getItem(LANG_STORAGE_KEY);
    if (isSupportedLang(saved)) return saved;
  } catch {
    // ignore storage errors
  }
  const candidates = navigator.languages?.length ? navigator.languages : [navigator.language];
  for (const cand of candidates) {
    const lower = (cand || "").toLowerCase();
    if (lower.startsWith("zh")) return "zh";
    if (lower.startsWith("ja")) return "ja";
    if (lower.startsWith("en")) return "en";
  }
  return "en";
}

export function persistLang(lang: Lang): void {
  try {
    localStorage.setItem(LANG_STORAGE_KEY, lang);
  } catch {
    // ignore storage errors
  }
}

export function platformLabel(t: TFunction, id: string, fallback?: string): string {
  const key = `platforms.${id}`;
  const translated = t(key as never, { defaultValue: "" }) as string;
  return translated || fallback || id;
}

export function formatRelativeTime(ts: number, lang: Lang, t: TFunction): string {
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return t("common.justNow");
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return t("common.minutesAgo", { count: diffMin });
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return t("common.hoursAgo", { count: diffHr });
  const diffDay = Math.floor(diffHr / 24);
  if (diffDay < 7) return t("common.daysAgo", { count: diffDay });
  return new Date(ts).toLocaleDateString(htmlLangCode(lang), {
    month: "short",
    day: "numeric"
  });
}
