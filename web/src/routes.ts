import { isSupportedLang, SUPPORTED_LANGS, type Lang } from "./i18n";

export const SEO_PLATFORMS = [
  "bilibili",
  "douyin",
  "xiaohongshu",
  "kuaishou",
  "weibo",
  "wechat",
  "tiktok",
  "x",
  "instagram",
  "threads",
  "telegram"
] as const;

export type SeoPlatform = (typeof SEO_PLATFORMS)[number];

export const LEGAL_PAGES = ["privacy", "terms", "dmca"] as const;
export type LegalPage = (typeof LEGAL_PAGES)[number];

export type ParsedRoute =
  | { page: "home"; lang: Lang | null }
  | { page: "platform"; platform: SeoPlatform; lang: Lang | null }
  | { page: "legal"; legal: LegalPage; lang: Lang | null }
  | { page: "item"; platform: string; shortId: string; lang: Lang | null };

export function isSeoPlatform(value: string): value is SeoPlatform {
  return (SEO_PLATFORMS as readonly string[]).includes(value);
}

export function isLegalPage(value: string): value is LegalPage {
  return (LEGAL_PAGES as readonly string[]).includes(value);
}

export function parseRoute(pathname: string): ParsedRoute {
  const segments = pathname
    .split("/")
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean);

  if (segments.length === 0) {
    return { page: "home", lang: null };
  }

  if (isSupportedLang(segments[0])) {
    const lang = segments[0];
    const second = segments[1];
    if (!second) return { page: "home", lang };
    if (second === "item") {
      if (segments.length >= 4) {
        return { page: "item", platform: segments[2], shortId: segments[3], lang };
      }
      if (segments.length === 3) {
        return { page: "item", platform: "generic", shortId: segments[2], lang };
      }
    }
    if (isSeoPlatform(second)) return { page: "platform", platform: second, lang };
    if (isLegalPage(second)) return { page: "legal", legal: second, lang };
    return { page: "home", lang };
  }

  const first = segments[0];
  if (first === "item") {
    if (segments.length >= 3) {
      return { page: "item", platform: segments[1], shortId: segments[2], lang: null };
    }
    if (segments.length === 2) {
      return { page: "item", platform: "generic", shortId: segments[1], lang: null };
    }
  }
  if (isSeoPlatform(first)) return { page: "platform", platform: first, lang: null };
  if (isLegalPage(first)) return { page: "legal", legal: first, lang: null };
  return { page: "home", lang: null };
}

export function buildItemPath(platform: string, shortId: string): string {
  const cleanPlatform = (platform || "generic").toLowerCase().replace(/[^a-z0-9_-]/g, "") || "generic";
  const cleanId = shortId.trim().toLowerCase();
  return `/item/${cleanPlatform}/${encodeURIComponent(cleanId)}`;
}

export function buildRoutePath(
  target:
    | { page: "home" }
    | { page: "platform"; platform: SeoPlatform }
    | { page: "legal"; legal: LegalPage }
    | { page: "item"; platform: string; shortId: string },
  lang: Lang
): string {
  if (target.page === "home") return `/${lang}`;
  if (target.page === "platform") return `/${lang}/${target.platform}`;
  if (target.page === "item") return buildItemPath(target.platform, target.shortId);
  return `/${lang}/${target.legal}`;
}

export function getAllPrerenderPaths(): string[] {
  const paths: string[] = ["/"];
  for (const lang of SUPPORTED_LANGS) {
    paths.push(`/${lang}`);
  }
  for (const lang of SUPPORTED_LANGS) {
    for (const platform of SEO_PLATFORMS) {
      paths.push(`/${lang}/${platform}`);
    }
  }
  for (const legal of LEGAL_PAGES) {
    paths.push(`/${legal}`);
  }
  for (const lang of SUPPORTED_LANGS) {
    for (const legal of LEGAL_PAGES) {
      paths.push(`/${lang}/${legal}`);
    }
  }
  return paths;
}
