import test from "node:test";
import assert from "node:assert/strict";
import {
  negotiateLang,
  parseAcceptLanguage,
  parseLangCookie,
  resolveNegotiatedAssetPath
} from "./lang.ts";
import worker from "./index.ts";

test("parseAcceptLanguage honors q-values and order", () => {
  assert.equal(parseAcceptLanguage("zh-CN,zh;q=0.9,en;q=0.8"), "zh");
  assert.equal(parseAcceptLanguage("zh-TW,en-US;q=0.8"), "zh");
  assert.equal(parseAcceptLanguage("ja-JP,ja;q=0.9,en-US;q=0.8"), "ja");
  assert.equal(parseAcceptLanguage("ko-KR,ko;q=0.9,ja;q=0.8,en;q=0.7"), "ja");
  assert.equal(parseAcceptLanguage("fr-FR;q=0.9,en-GB;q=0.5,zh-CN;q=0.8"), "zh");
  assert.equal(parseAcceptLanguage("zh-CN;q=0,en-US;q=0.7"), "en");
  assert.equal(parseAcceptLanguage("fr-FR,de-DE;q=0.9"), null);
  assert.equal(parseAcceptLanguage(""), null);
});

test("parseLangCookie extracts mediakit_lang safely", () => {
  assert.equal(parseLangCookie("foo=1; mediakit_lang=ja; bar=2"), "ja");
  assert.equal(parseLangCookie("mediakit_lang=ZH"), "zh");
  assert.equal(parseLangCookie("mediakit_lang=fr"), null);
  assert.equal(parseLangCookie(null), null);
});

test("negotiateLang enforces query > cookie > accept-language > default(en)", () => {
  assert.deepEqual(
    negotiateLang({
      queryLang: "ja",
      cookieHeader: "mediakit_lang=zh",
      acceptLanguage: "en-US"
    }),
    { lang: "ja", source: "query" }
  );

  assert.deepEqual(
    negotiateLang({
      cookieHeader: "mediakit_lang=zh",
      acceptLanguage: "ja-JP,ja;q=0.9"
    }),
    { lang: "zh", source: "cookie" }
  );

  assert.deepEqual(
    negotiateLang({
      acceptLanguage: "ja-JP,ja;q=0.9,en;q=0.8"
    }),
    { lang: "ja", source: "accept-language" }
  );

  assert.deepEqual(
    negotiateLang({
      acceptLanguage: "de-DE,fr-FR;q=0.8"
    }),
    { lang: "en", source: "default" }
  );

  assert.deepEqual(negotiateLang({}), { lang: "en", source: "default" });
});

test("resolveNegotiatedAssetPath maps unprefixed routes only", () => {
  assert.equal(resolveNegotiatedAssetPath("/", "ja"), "/_i18n/home.ja.html");
  assert.equal(resolveNegotiatedAssetPath("/privacy", "en"), "/_i18n/legal-privacy.en.html");
  assert.equal(resolveNegotiatedAssetPath("/douyin/", "zh"), "/_i18n/platform-douyin.zh.html");
  assert.equal(resolveNegotiatedAssetPath("/item/bilibili/abc123", "ja"), "/_i18n/home.ja.html");
  assert.equal(resolveNegotiatedAssetPath("/zh/douyin", "en"), null);
  assert.equal(resolveNegotiatedAssetPath("/assets/index.js", "zh"), null);
});

test("worker serves negotiated HTML with Vary/Cache-Control and blocks /_i18n/*", async () => {
  const fetched: string[] = [];
  const fakeAssets = {
    async fetch(input: RequestInfo | URL): Promise<Response> {
      const reqUrl = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      fetched.push(new URL(reqUrl).pathname);
      return new Response(`<html lang="ja"><body>ok:${new URL(reqUrl).pathname}</body></html>`, {
        status: 200,
        headers: { "Content-Type": "text/html; charset=utf-8" }
      });
    }
  };

  // Direct /_i18n/* request is blocked with 404.
  const blocked = await worker.fetch(new Request("https://example.com/_i18n/home.ja.html"), {
    ASSETS: fakeAssets
  });
  assert.equal(blocked.status, 404);
  assert.equal(fetched.length, 0);

  // Unprefixed "/" negotiates ja via Accept-Language.
  const res = await worker.fetch(
    new Request("https://example.com/", {
      headers: { "Accept-Language": "ja-JP,ja;q=0.9,en;q=0.8" }
    }),
    { ASSETS: fakeAssets }
  );
  assert.equal(res.status, 200);
  assert.equal(fetched[0], "/_i18n/home.ja.html");
  assert.equal(res.headers.get("X-Mediakit-Lang"), "ja");
  assert.equal(res.headers.get("X-Mediakit-Lang-Source"), "accept-language");
  assert.equal(res.headers.get("Vary"), "Accept-Language, Cookie");
  assert.equal(res.headers.get("Cache-Control"), "private, no-cache");

  // Cookie overrides Accept-Language.
  const resCookie = await worker.fetch(
    new Request("https://example.com/privacy", {
      headers: {
        Cookie: "mediakit_lang=zh",
        "Accept-Language": "en-US,en;q=0.9"
      }
    }),
    { ASSETS: fakeAssets }
  );
  assert.equal(resCookie.status, 200);
  assert.equal(fetched[1], "/_i18n/legal-privacy.zh.html");
  assert.equal(resCookie.headers.get("X-Mediakit-Lang"), "zh");
  assert.equal(resCookie.headers.get("X-Mediakit-Lang-Source"), "cookie");
});
