import { StrictMode } from "react";
import { renderToString } from "react-dom/server";
import { I18nextProvider } from "react-i18next";
import { App } from "./App";
import { createSsrI18n, DEFAULT_LANG, SUPPORTED_LANGS, type Lang } from "./i18n";
import { getAllPrerenderPaths, LEGAL_PAGES, parseRoute, SEO_PLATFORMS } from "./routes";
import {
  buildSeoMeta,
  generateAdsTxt,
  generateRobotsTxt,
  generateSitemapXml,
  renderSeoHeadTags
} from "./seo";

export {
  getAllPrerenderPaths,
  generateAdsTxt,
  generateRobotsTxt,
  generateSitemapXml,
  SUPPORTED_LANGS,
  LEGAL_PAGES,
  SEO_PLATFORMS
};

export interface RenderedRoute {
  lang: Lang;
  htmlLang: string;
  headTags: string;
  appHtml: string;
}

export function renderRoute(
  pathname: string,
  siteUrl: string,
  adsenseClient?: string,
  overrideLang?: Lang
): RenderedRoute {
  const route = parseRoute(pathname);
  const lang = overrideLang ?? route.lang ?? DEFAULT_LANG;
  const i18n = createSsrI18n(lang);

  const appHtml = renderToString(
    <StrictMode>
      <I18nextProvider i18n={i18n}>
        <App initialPath={pathname} />
      </I18nextProvider>
    </StrictMode>
  );

  const meta = buildSeoMeta(route, lang, i18n.t.bind(i18n), siteUrl);
  const headTags = renderSeoHeadTags(meta, adsenseClient);

  return {
    lang,
    htmlLang: meta.htmlLang,
    headTags,
    appHtml
  };
}
