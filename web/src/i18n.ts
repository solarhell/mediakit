import i18next, { type i18n as I18nInstance, type TFunction } from "i18next";
import { initReactI18next } from "react-i18next";
import zh from "./locales/zh.json";
import en from "./locales/en.json";
import ja from "./locales/ja.json";

export const SUPPORTED_LANGS = ["zh", "en", "ja"] as const;
export type Lang = (typeof SUPPORTED_LANGS)[number];

export const DEFAULT_LANG: Lang = "zh";
export const LANG_STORAGE_KEY = "mediakit_lang_v1";
export const LANG_COOKIE_NAME = "mediakit_lang";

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
 * Initializes the singleton browser i18next instance with an explicit initial
 * language matching the Edge-negotiated / SSR HTML to prevent hydration mismatch.
 */
export function initClientI18n(initialLang: Lang): I18nInstance {
  if (!i18next.isInitialized) {
    void i18next.use(initReactI18next).init({
      resources,
      lng: initialLang,
      fallbackLng: "en",
      supportedLngs: [...SUPPORTED_LANGS],
      load: "languageOnly",
      nonExplicitSupportedLngs: true,
      interpolation: { escapeValue: false },
      initAsync: false
    });
  } else if (i18next.resolvedLanguage !== initialLang) {
    void i18next.changeLanguage(initialLang);
  }
  return i18next;
}

export function readQueryLang(): Lang | null {
  if (typeof window === "undefined") return null;
  try {
    const raw = new URLSearchParams(window.location.search).get("lang");
    if (!raw) return null;
    const lower = raw.trim().toLowerCase();
    if (lower.startsWith("zh")) return "zh";
    if (lower.startsWith("ja")) return "ja";
    if (lower.startsWith("en")) return "en";
  } catch {
    // ignore URL parse errors
  }
  return null;
}

export function readCookieLang(): Lang | null {
  if (typeof document === "undefined") return null;
  const parts = (document.cookie || "").split(";");
  for (const part of parts) {
    const eq = part.indexOf("=");
    if (eq <= 0) continue;
    const key = part.slice(0, eq).trim();
    if (key !== LANG_COOKIE_NAME) continue;
    const val = decodeURIComponent(part.slice(eq + 1).trim()).toLowerCase();
    if (isSupportedLang(val)) return val;
  }
  return null;
}

export function readSavedLang(): Lang | null {
  if (typeof window === "undefined") return null;
  try {
    const saved = localStorage.getItem(LANG_STORAGE_KEY);
    if (isSupportedLang(saved)) return saved;
  } catch {
    // ignore storage errors
  }
  return readCookieLang();
}

export function detectPreferredBrowserLang(): Lang {
  if (typeof window === "undefined") return DEFAULT_LANG;
  const fromQuery = readQueryLang();
  if (fromQuery) return fromQuery;

  const saved = readSavedLang();
  if (saved) return saved;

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
  if (typeof window !== "undefined") {
    try {
      localStorage.setItem(LANG_STORAGE_KEY, lang);
    } catch {
      // ignore storage errors
    }
  }
  if (typeof document !== "undefined") {
    try {
      const secure = typeof window !== "undefined" && window.location.protocol === "https:" ? "; Secure" : "";
      document.cookie = `${LANG_COOKIE_NAME}=${lang}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
    } catch {
      // ignore cookie errors
    }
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
