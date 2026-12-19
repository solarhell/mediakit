import { negotiateLang, resolveNegotiatedAssetPath } from "./lang.ts";

interface AssetsFetcher {
  fetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response>;
}

interface Env {
  ASSETS: AssetsFetcher;
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const url = new URL(request.url);
    const cleanPath = url.pathname.replace(/\/+$/, "") || "/";

    // Never expose internal prerendered language variants directly.
    if (cleanPath === "/_i18n" || cleanPath.startsWith("/_i18n/")) {
      return new Response("Not Found", {
        status: 404,
        headers: {
          "Content-Type": "text/plain; charset=utf-8",
          "Cache-Control": "no-store"
        }
      });
    }

    if (request.method !== "GET" && request.method !== "HEAD") {
      return env.ASSETS.fetch(request);
    }

    const { lang, source } = negotiateLang({
      queryLang: url.searchParams.get("lang"),
      cookieHeader: request.headers.get("Cookie"),
      acceptLanguage: request.headers.get("Accept-Language")
    });

    const assetPath = resolveNegotiatedAssetPath(cleanPath, lang);
    if (!assetPath) {
      return env.ASSETS.fetch(request);
    }

    const assetUrl = new URL(assetPath, url.origin);
    const assetReq = new Request(assetUrl.toString(), {
      method: request.method,
      headers: {
        Accept: request.headers.get("Accept") || "text/html,*/*;q=0.8"
      }
    });

    const assetRes = await env.ASSETS.fetch(assetReq);
    if (!assetRes.ok) {
      return env.ASSETS.fetch(request);
    }

    const headers = new Headers(assetRes.headers);
    headers.set("Content-Type", "text/html; charset=utf-8");
    headers.set("Vary", "Accept-Language, Cookie");
    headers.set("Cache-Control", "private, no-cache");
    headers.set("X-Mediakit-Lang", lang);
    headers.set("X-Mediakit-Lang-Source", source);

    return new Response(request.method === "HEAD" ? null : assetRes.body, {
      status: assetRes.status,
      headers
    });
  }
};
