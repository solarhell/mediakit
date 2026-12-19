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
    generateRobotsTxt
  } = await import(serverEntryUrl);

  const routes = getAllPrerenderPaths();
  for (const routePath of routes) {
    const { htmlLang, headTags, appHtml } = renderRoute(routePath, siteUrl, adsenseClient);
    const normalizedRoute = routePath === "/" ? "/" : routePath.replace(/\/+$/, "");
    const html = template
      .replace(/<html lang="[^"]*">/, `<html lang="${htmlLang}">`)
      .replace("<!--SEO_HEAD-->", () => headTags)
      .replace(
        '<div id="root"><!--APP_HTML--></div>',
        () => `<div id="root" data-ssr-path="${normalizedRoute}">${appHtml}</div>`
      );

    const outFile =
      routePath === "/"
        ? templatePath
        : path.join(distDir, `${routePath.replace(/^\/+/, "")}.html`);

    await fs.mkdir(path.dirname(outFile), { recursive: true });
    await fs.writeFile(outFile, html, "utf8");
  }

  await fs.writeFile(path.join(distDir, "sitemap.xml"), generateSitemapXml(siteUrl), "utf8");
  await fs.writeFile(path.join(distDir, "robots.txt"), generateRobotsTxt(siteUrl), "utf8");
  const adsTxt = generateAdsTxt(adsenseClient);
  if (adsTxt) {
    await fs.writeFile(path.join(distDir, "ads.txt"), adsTxt, "utf8");
  }
  await fs.rm(ssrDir, { recursive: true, force: true });

  console.log(
    `Prerendered ${routes.length} routes + sitemap.xml + robots.txt${adsTxt ? " + ads.txt" : ""} for ${siteUrl}`
  );
}

main().catch((err) => {
  console.error("Prerender failed:", err);
  process.exit(1);
});
