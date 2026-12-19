import fs from "node:fs/promises";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const webRoot = path.resolve(__dirname, "..");
const cfAssetsDir = path.join(webRoot, ".cloudflare", "output", "v1", "workers", "default", "assets");
const legacyDistDir = path.join(webRoot, "dist");
const ssrDir = path.join(webRoot, "dist-ssr");
const siteUrl = (process.env.VITE_SITE_URL || "https://mediakit.example.com").replace(/\/+$/, "");
const adsenseClient = (process.env.VITE_ADSENSE_CLIENT || "").trim();

async function resolveDistDir() {
  try {
    await fs.access(path.join(cfAssetsDir, "index.html"));
    return cfAssetsDir;
  } catch {
    return legacyDistDir;
  }
}

function injectDocument(template, normalizedRoute, rendered) {
  return template
    .replace(/<html lang="[^"]*">/, `<html lang="${rendered.htmlLang}">`)
    .replace("<!--SEO_HEAD-->", () => rendered.headTags)
    .replace(
      '<div id="root"><!--APP_HTML--></div>',
      () =>
        `<div id="root" data-ssr-path="${normalizedRoute}" data-ssr-lang="${rendered.lang}">${rendered.appHtml}</div>`
    );
}

async function main() {
  const distDir = await resolveDistDir();
  const templatePath = path.join(distDir, "index.html");
  const template = await fs.readFile(templatePath, "utf8");

  if (!template.includes("<!--SEO_HEAD-->") || !template.includes("<!--APP_HTML-->")) {
    throw new Error("dist/index.html is missing <!--SEO_HEAD--> or <!--APP_HTML--> markers");
  }

  const serverEntryUrl = pathToFileURL(path.join(ssrDir, "entry-server.js")).href;
  const {
    getAllPrerenderPaths,
    renderRoute,
    generateAdsTxt,
    generateSitemapXml,
    generateRobotsTxt,
    SUPPORTED_LANGS,
    LEGAL_PAGES,
    SEO_PLATFORMS
  } = await import(serverEntryUrl);

  const routes = getAllPrerenderPaths();
  for (const routePath of routes) {
    const rendered = renderRoute(routePath, siteUrl, adsenseClient);
    const normalizedRoute = routePath === "/" ? "/" : routePath.replace(/\/+$/, "");
    const html = injectDocument(template, normalizedRoute, rendered);

    const outFile =
      routePath === "/"
        ? templatePath
        : path.join(distDir, `${routePath.replace(/^\/+/, "")}.html`);

    await fs.mkdir(path.dirname(outFile), { recursive: true });
    await fs.writeFile(outFile, html, "utf8");
  }

  // Prerender internal per-language variants under /_i18n/ for zero-flicker
  // Edge negotiation on unprefixed routes (/, /privacy, /terms, /dmca, /<platform>, /item/*).
  const i18nDir = path.join(distDir, "_i18n");
  await fs.mkdir(i18nDir, { recursive: true });
  let negotiatedCount = 0;

  for (const lang of SUPPORTED_LANGS) {
    const homeRendered = renderRoute("/", siteUrl, adsenseClient, lang);
    await fs.writeFile(
      path.join(i18nDir, `home.${lang}.html`),
      injectDocument(template, "/", homeRendered),
      "utf8"
    );
    negotiatedCount++;

    for (const legal of LEGAL_PAGES) {
      const legalPath = `/${legal}`;
      const rendered = renderRoute(legalPath, siteUrl, adsenseClient, lang);
      await fs.writeFile(
        path.join(i18nDir, `legal-${legal}.${lang}.html`),
        injectDocument(template, legalPath, rendered),
        "utf8"
      );
      negotiatedCount++;
    }

    for (const platform of SEO_PLATFORMS) {
      const platformPath = `/${platform}`;
      const rendered = renderRoute(platformPath, siteUrl, adsenseClient, lang);
      await fs.writeFile(
        path.join(i18nDir, `platform-${platform}.${lang}.html`),
        injectDocument(template, platformPath, rendered),
        "utf8"
      );
      negotiatedCount++;
    }
  }

  await fs.writeFile(path.join(distDir, "sitemap.xml"), generateSitemapXml(siteUrl), "utf8");
  await fs.writeFile(path.join(distDir, "robots.txt"), generateRobotsTxt(siteUrl), "utf8");
  const adsTxt = generateAdsTxt(adsenseClient);
  if (adsTxt) {
    await fs.writeFile(path.join(distDir, "ads.txt"), adsTxt, "utf8");
  }
  await fs.rm(ssrDir, { recursive: true, force: true });

  console.log(
    `Prerendered ${routes.length} public routes + ${negotiatedCount} edge-i18n variants + sitemap.xml + robots.txt${adsTxt ? " + ads.txt" : ""} for ${siteUrl}`
  );
}

main().catch((err) => {
  console.error("Prerender failed:", err);
  process.exit(1);
});
