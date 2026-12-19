import type { TFunction } from "i18next";
import {
  hreflangCode,
  htmlLangCode,
  ogLocaleCode,
  platformLabel,
  SUPPORTED_LANGS,
  type Lang
} from "./i18n";
import { buildItemPath, buildRoutePath, LEGAL_PAGES, SEO_PLATFORMS, type ParsedRoute } from "./routes";

export interface HreflangLink {
  hreflang: string;
  href: string;
}

export interface SeoMeta {
  title: string;
  description: string;
  canonical: string;
  htmlLang: string;
  ogLocale: string;
  ogLocaleAlternates: string[];
  ogImage: string;
  ogImageAlt: string;
  robots?: string;
  alternates: HreflangLink[];
  jsonLd: Record<string, unknown>[];
}

interface FaqItem {
  q: string;
  a: string;
}

export function normalizeSiteUrl(raw?: string): string {
  const value = (raw || "").trim().replace(/\/+$/, "");
  if (value) return value;
  if (typeof window !== "undefined" && window.location?.origin) {
    return window.location.origin.replace(/\/+$/, "");
  }
  return "https://mediakit.example.com";
}

function buildAlternates(route: ParsedRoute, base: string): HreflangLink[] {
  if (route.page === "item") {
    return [];
  }
  if (route.page === "home") {
    return [
      ...SUPPORTED_LANGS.map((l) => ({ hreflang: hreflangCode(l), href: `${base}/${l}` })),
      { hreflang: "x-default", href: `${base}/` }
    ];
  }
  if (route.page === "platform") {
    return [
      ...SUPPORTED_LANGS.map((l) => ({
        hreflang: hreflangCode(l),
        href: `${base}/${l}/${route.platform}`
      })),
      { hreflang: "x-default", href: `${base}/en/${route.platform}` }
    ];
  }
  return [
    ...SUPPORTED_LANGS.map((l) => ({
      hreflang: hreflangCode(l),
      href: `${base}/${l}/${route.legal}`
    })),
    { hreflang: "x-default", href: `${base}/en/${route.legal}` }
  ];
}

export function buildSeoMeta(
  route: ParsedRoute,
  lang: Lang,
  t: TFunction,
  rawSiteUrl?: string,
  itemTitle?: string
): SeoMeta {
  const base = normalizeSiteUrl(rawSiteUrl);
  const alternates = buildAlternates(route, base);
  const htmlLang = htmlLangCode(lang);
  const ogLocale = ogLocaleCode(lang);
  const ogLocaleAlternates =
    route.page === "item"
      ? []
      : SUPPORTED_LANGS.filter((l) => l !== lang).map((l) => ogLocaleCode(l));
  const ogImage = `${base}/og-image.png`;
  const ogImageAlt = "MediaKit — Free Watermark-Free HD Video, Audio & Gallery Saver";

  if (route.page === "item") {
    const cleanTitle = (itemTitle || "").trim();
    const title = cleanTitle ? `${cleanTitle} | MediaKit` : "MediaKit";
    const description = t("seo.homeDescription");
    const canonical = `${base}${buildItemPath(route.platform, route.shortId)}`;
    return {
      title,
      description,
      canonical,
      htmlLang,
      ogLocale,
      ogLocaleAlternates: [],
      ogImage,
      ogImageAlt,
      robots: "noindex, nofollow",
      alternates: [],
      jsonLd: []
    };
  }

  if (route.page === "home") {
    const title = t("seo.homeTitle");
    const description = t("seo.homeDescription");
    const canonical = route.lang === null ? `${base}/` : `${base}/${lang}`;
    const faqs = t("common.faqs", { returnObjects: true }) as FaqItem[];

    const jsonLd: Record<string, unknown>[] = [
      {
        "@context": "https://schema.org",
        "@type": "WebSite",
        name: "MediaKit",
        url: `${base}/`,
        inLanguage: htmlLang
      },
      {
        "@context": "https://schema.org",
        "@type": "WebApplication",
        name: "MediaKit",
        url: canonical,
        image: ogImage,
        applicationCategory: "MultimediaApplication",
        operatingSystem: "Any",
        inLanguage: htmlLang,
        description,
        offers: {
          "@type": "Offer",
          price: "0",
          priceCurrency: "USD"
        }
      },
      {
        "@context": "https://schema.org",
        "@type": "FAQPage",
        mainEntity: faqs.map((item) => ({
          "@type": "Question",
          name: item.q,
          acceptedAnswer: {
            "@type": "Answer",
            text: item.a
          }
        }))
      }
    ];

    return {
      title,
      description,
      canonical,
      htmlLang,
      ogLocale,
      ogLocaleAlternates,
      ogImage,
      ogImageAlt,
      alternates,
      jsonLd
    };
  }

  if (route.page === "platform") {
    const p = route.platform;
    const title = t(`platformPages.${p}.title`);
    const description = t(`platformPages.${p}.description`);
    const canonical = `${base}${buildRoutePath(route, lang)}`;
    const platformName = platformLabel(t, p);
    const platformFaqs = t(`platformPages.${p}.faqs`, { returnObjects: true }) as FaqItem[];
    const commonFaqs = t("common.faqs", { returnObjects: true }) as FaqItem[];
    const allFaqs = [...platformFaqs, ...commonFaqs.slice(0, 2)];

    const jsonLd: Record<string, unknown>[] = [
      {
        "@context": "https://schema.org",
        "@type": "WebApplication",
        name: `MediaKit — ${platformName}`,
        url: canonical,
        image: ogImage,
        applicationCategory: "MultimediaApplication",
        operatingSystem: "Any",
        inLanguage: htmlLang,
        description,
        offers: {
          "@type": "Offer",
          price: "0",
          priceCurrency: "USD"
        }
      },
      {
        "@context": "https://schema.org",
        "@type": "BreadcrumbList",
        itemListElement: [
          {
            "@type": "ListItem",
            position: 1,
            name: "MediaKit",
            item: `${base}/${lang}`
          },
          {
            "@type": "ListItem",
            position: 2,
            name: platformName,
            item: canonical
          }
        ]
      },
      {
        "@context": "https://schema.org",
        "@type": "FAQPage",
        mainEntity: allFaqs.map((item) => ({
          "@type": "Question",
          name: item.q,
          acceptedAnswer: {
            "@type": "Answer",
            text: item.a
          }
        }))
      }
    ];

    return {
      title,
      description,
      canonical,
      htmlLang,
      ogLocale,
      ogLocaleAlternates,
      ogImage,
      ogImageAlt: `${platformName} — ${ogImageAlt}`,
      alternates,
      jsonLd
    };
  }

  const l = route.legal;
  const legalTitle = t(`legal.${l}.title`);
  const title = `${legalTitle} | MediaKit`;
  const description = t(`legal.${l}.description`);
  const canonical = `${base}${buildRoutePath(route, lang)}`;
  const jsonLd: Record<string, unknown>[] = [
    {
      "@context": "https://schema.org",
      "@type": "BreadcrumbList",
      itemListElement: [
        {
          "@type": "ListItem",
          position: 1,
          name: "MediaKit",
          item: `${base}/${lang}`
        },
        {
          "@type": "ListItem",
          position: 2,
          name: legalTitle,
          item: canonical
        }
      ]
    }
  ];

  return {
    title,
    description,
    canonical,
    htmlLang,
    ogLocale,
    ogLocaleAlternates,
    ogImage,
    ogImageAlt,
    alternates,
    jsonLd
  };
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function serializeJsonLd(blocks: Record<string, unknown>[]): string {
  const payload = blocks.length === 1 ? blocks[0] : blocks;
  return JSON.stringify(payload).replace(/<\/script/gi, "<\\/script");
}

export function normalizeAdsenseClient(raw?: string): string {
  const cleaned = (raw || "").trim();
  if (!cleaned) return "";
  if (/^ca-pub-\d{10,20}$/.test(cleaned)) return cleaned;
  if (/^pub-\d{10,20}$/.test(cleaned)) return `ca-${cleaned}`;
  return "";
}

export function generateAdsTxt(rawAdsenseClient?: string): string | null {
  const client = normalizeAdsenseClient(rawAdsenseClient);
  if (!client) return null;
  const pubId = client.replace(/^ca-/, "");
  return `google.com, ${pubId}, DIRECT, f08c47fec0942fa0\n`;
}

export function renderSeoHeadTags(meta: SeoMeta, rawAdsenseClient?: string): string {
  const lines: string[] = [
    `<title>${escapeHtml(meta.title)}</title>`,
    `<meta name="description" content="${escapeHtml(meta.description)}" />`
  ];
  if (meta.robots) {
    lines.push(`<meta name="robots" content="${escapeHtml(meta.robots)}" />`);
  }
  lines.push(`<link rel="canonical" href="${escapeHtml(meta.canonical)}" />`);
  for (const alt of meta.alternates) {
    lines.push(
      `<link rel="alternate" hreflang="${escapeHtml(alt.hreflang)}" href="${escapeHtml(alt.href)}" />`
    );
  }
  lines.push(
    `<meta property="og:type" content="website" />`,
    `<meta property="og:site_name" content="MediaKit" />`,
    `<meta property="og:locale" content="${escapeHtml(meta.ogLocale)}" />`,
    ...meta.ogLocaleAlternates.map(
      (loc) => `<meta property="og:locale:alternate" content="${escapeHtml(loc)}" />`
    ),
    `<meta property="og:title" content="${escapeHtml(meta.title)}" />`,
    `<meta property="og:description" content="${escapeHtml(meta.description)}" />`,
    `<meta property="og:url" content="${escapeHtml(meta.canonical)}" />`,
    `<meta property="og:image" content="${escapeHtml(meta.ogImage)}" />`,
    `<meta property="og:image:width" content="1200" />`,
    `<meta property="og:image:height" content="630" />`,
    `<meta property="og:image:alt" content="${escapeHtml(meta.ogImageAlt)}" />`,
    `<meta name="twitter:card" content="summary_large_image" />`,
    `<meta name="twitter:title" content="${escapeHtml(meta.title)}" />`,
    `<meta name="twitter:description" content="${escapeHtml(meta.description)}" />`,
    `<meta name="twitter:image" content="${escapeHtml(meta.ogImage)}" />`
  );
  if (meta.jsonLd.length > 0) {
    lines.push(
      `<script id="mediakit-jsonld" type="application/ld+json">${serializeJsonLd(meta.jsonLd)}</script>`
    );
  }
  const adsClient = normalizeAdsenseClient(rawAdsenseClient);
  if (adsClient) {
    lines.push(
      `<script async src="https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js?client=${escapeHtml(adsClient)}" crossorigin="anonymous"></script>`
    );
  }
  return lines.join("\n    ");
}

function upsertMeta(attr: "name" | "property", key: string, content: string): void {
  let el = document.head.querySelector<HTMLMetaElement>(`meta[${attr}="${key}"]`);
  if (!el) {
    el = document.createElement("meta");
    el.setAttribute(attr, key);
    document.head.appendChild(el);
  }
  el.setAttribute("content", content);
}

export function applySeoMetaToDocument(meta: SeoMeta): void {
  if (typeof document === "undefined") return;
  document.documentElement.lang = meta.htmlLang;
  document.title = meta.title;

  upsertMeta("name", "description", meta.description);
  if (meta.robots) {
    upsertMeta("name", "robots", meta.robots);
  } else {
    document.head.querySelector('meta[name="robots"]')?.remove();
  }
  upsertMeta("property", "og:locale", meta.ogLocale);
  upsertMeta("property", "og:title", meta.title);
  upsertMeta("property", "og:description", meta.description);
  upsertMeta("property", "og:url", meta.canonical);
  upsertMeta("property", "og:image", meta.ogImage);
  upsertMeta("property", "og:image:alt", meta.ogImageAlt);
  upsertMeta("name", "twitter:card", "summary_large_image");
  upsertMeta("name", "twitter:title", meta.title);
  upsertMeta("name", "twitter:description", meta.description);
  upsertMeta("name", "twitter:image", meta.ogImage);

  let canonical = document.head.querySelector<HTMLLinkElement>('link[rel="canonical"]');
  if (!canonical) {
    canonical = document.createElement("link");
    canonical.rel = "canonical";
    document.head.appendChild(canonical);
  }
  canonical.href = meta.canonical;

  document.head
    .querySelectorAll('link[rel="alternate"][hreflang]')
    .forEach((node) => node.remove());
  for (const alt of meta.alternates) {
    const link = document.createElement("link");
    link.rel = "alternate";
    link.hreflang = alt.hreflang;
    link.href = alt.href;
    document.head.appendChild(link);
  }

  const existingScript = document.getElementById("mediakit-jsonld") as HTMLScriptElement | null;
  if (meta.jsonLd.length === 0) {
    existingScript?.remove();
    return;
  }
  const script = existingScript ?? document.createElement("script");
  if (!existingScript) {
    script.id = "mediakit-jsonld";
    script.type = "application/ld+json";
    document.head.appendChild(script);
  }
  script.textContent = JSON.stringify(meta.jsonLd.length === 1 ? meta.jsonLd[0] : meta.jsonLd);
}

export function generateSitemapXml(rawSiteUrl: string): string {
  const base = normalizeSiteUrl(rawSiteUrl);
  const entries: Array<{ loc: string; priority: string; alternates: HreflangLink[] }> = [];

  const homeAlts = buildAlternates({ page: "home", lang: null }, base);
  entries.push({ loc: `${base}/`, priority: "1.0", alternates: homeAlts });
  for (const lang of SUPPORTED_LANGS) {
    entries.push({ loc: `${base}/${lang}`, priority: "1.0", alternates: homeAlts });
  }

  for (const platform of SEO_PLATFORMS) {
    const alts = buildAlternates({ page: "platform", platform, lang: null }, base);
    for (const lang of SUPPORTED_LANGS) {
      entries.push({ loc: `${base}/${lang}/${platform}`, priority: "0.8", alternates: alts });
    }
  }

  for (const legal of LEGAL_PAGES) {
    const alts = buildAlternates({ page: "legal", legal, lang: null }, base);
    for (const lang of SUPPORTED_LANGS) {
      entries.push({ loc: `${base}/${lang}/${legal}`, priority: "0.3", alternates: alts });
    }
  }

  const urls = entries
    .map((entry) => {
      const links = entry.alternates
        .map(
          (alt) =>
            `    <xhtml:link rel="alternate" hreflang="${escapeHtml(alt.hreflang)}" href="${escapeHtml(alt.href)}" />`
        )
        .join("\n");
      return `  <url>\n    <loc>${escapeHtml(entry.loc)}</loc>\n${links}\n    <priority>${entry.priority}</priority>\n  </url>`;
    })
    .join("\n");

  return `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"\n        xmlns:xhtml="http://www.w3.org/1999/xhtml">\n${urls}\n</urlset>\n`;
}

export function generateRobotsTxt(rawSiteUrl: string): string {
  const base = normalizeSiteUrl(rawSiteUrl);
  return `User-agent: *\nAllow: /\nDisallow: /_i18n/\n\nSitemap: ${base}/sitemap.xml\n`;
}
