import "@videojs/react/i18n/locales/zh-CN/register";
import "@videojs/react/i18n/locales/ja/register";
import { createI18n } from "@videojs/react/i18n";
import type { Lang } from "../i18n";

export const { I18nProvider: PlayerI18nProvider } = createI18n();

export function toPlayerLocale(lang: Lang): "zh-CN" | "en" | "ja" {
  if (lang === "zh") return "zh-CN";
  if (lang === "ja") return "ja";
  return "en";
}
