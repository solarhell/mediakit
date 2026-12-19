export const SUPPORTED_LANGS = ["zh", "en", "ja"] as const;
export type Lang = (typeof SUPPORTED_LANGS)[number];

export const LANG_COOKIE_NAME = "mediakit_lang";
export const DEFAULT_NEGOTIATED_LANG: Lang = "en";

export const NEGOTIATED_LEGAL_PAGES = ["privacy", "terms", "dmca"] as const;
export const NEGOTIATED_PLATFORMS = [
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

export type LangSource = "query" | "cookie" | "accept-language" | "default";

export interface NegotiatedLang {
  lang: Lang;
  source: LangSource;
}

export function isSupportedLang(value: string | undefined | null): value is Lang {
  return value === "zh" || value === "en" || value === "ja";
}

export function matchLangTag(rawTag: string | undefined | null): Lang | null {
  if (!rawTag) return null;
  const lower = rawTag.trim().toLowerCase();
  if (!lower || lower === "*") return null;
  if (lower === "zh" || lower.startsWith("zh-") || lower.startsWith("zh_")) return "zh";
  if (lower === "ja" || lower.startsWith("ja-") || lower.startsWith("ja_")) return "ja";
  if (lower === "en" || lower.startsWith("en-") || lower.startsWith("en_")) return "en";
  return null;
}

export function parseLangCookie(cookieHeader: string | null | undefined): Lang | null {
  if (!cookieHeader) return null;
  const parts = cookieHeader.split(";");
  for (const part of parts) {
    const eq = part.indexOf("=");
    if (eq <= 0) continue;
    const key = part.slice(0, eq).trim();
    if (key !== LANG_COOKIE_NAME) continue;
    const rawVal = part.slice(eq + 1).trim();
    try {
      const decoded = decodeURIComponent(rawVal).toLowerCase();
      if (isSupportedLang(decoded)) return decoded;
    } catch {
      const lower = rawVal.toLowerCase();
      if (isSupportedLang(lower)) return lower;
    }
  }
  return null;
}

/**
 * Parses an RFC 9110 Accept-Language header honoring quality weights (q-values)
 * and original ordering on ties.
 */
export function parseAcceptLanguage(header: string | null | undefined): Lang | null {
  if (!header) return null;
  const weighted: Array<{ lang: Lang; q: number; idx: number }> = [];
  const entries = header.split(",");

  for (let idx = 0; idx < entries.length; idx++) {
    const entry = entries[idx].trim();
    if (!entry) continue;

    const segments = entry.split(";");
    const tag = segments[0]?.trim();
    const matched = matchLangTag(tag);
    if (!matched) continue;

    let q = 1;
    let validQ = true;
    for (let i = 1; i < segments.length; i++) {
      const param = segments[i].trim().toLowerCase();
      if (!param.startsWith("q=")) continue;
      const parsed = Number.parseFloat(param.slice(2));
      if (!Number.isFinite(parsed) || parsed < 0 || parsed > 1) {
        validQ = false;
      } else {
        q = parsed;
      }
      break;
    }
    if (!validQ || q <= 0) continue;
    weighted.push({ lang: matched, q, idx });
  }

  if (weighted.length === 0) return null;
  weighted.sort((a, b) => (b.q !== a.q ? b.q - a.q : a.idx - b.idx));
  return weighted[0].lang;
}

export function negotiateLang(input: {
  queryLang?: string | null;
  cookieHeader?: string | null;
  acceptLanguage?: string | null;
}): NegotiatedLang {
  const queryMatched = matchLangTag(input.queryLang);
  if (queryMatched) {
    return { lang: queryMatched, source: "query" };
  }

  const cookieMatched = parseLangCookie(input.cookieHeader);
  if (cookieMatched) {
    return { lang: cookieMatched, source: "cookie" };
  }

  const acceptMatched = parseAcceptLanguage(input.acceptLanguage);
  if (acceptMatched) {
    return { lang: acceptMatched, source: "accept-language" };
  }

  return { lang: DEFAULT_NEGOTIATED_LANG, source: "default" };
}

/**
 * Maps an unprefixed public pathname + negotiated language to its internal
 * prerendered HTML asset path under /_i18n/, or null if static assets should
 * serve the request directly.
 */
export function resolveNegotiatedAssetPath(pathname: string, lang: Lang): string | null {
  const clean = pathname.replace(/\/+$/, "") || "/";
  if (clean === "/") {
    return `/_i18n/home.${lang}.html`;
  }
  if (clean === "/item" || clean.startsWith("/item/")) {
    return `/_i18n/home.${lang}.html`;
  }
  const single = clean.slice(1).toLowerCase();
  if (!single.includes("/")) {
    if ((NEGOTIATED_LEGAL_PAGES as readonly string[]).includes(single)) {
      return `/_i18n/legal-${single}.${lang}.html`;
    }
    if ((NEGOTIATED_PLATFORMS as readonly string[]).includes(single)) {
      return `/_i18n/platform-${single}.${lang}.html`;
    }
  }
  return null;
}
