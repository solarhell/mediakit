import { FormEvent, lazy, type MouseEvent, Suspense, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Code, ConnectError } from "@connectrpc/connect";
import { mediaClient } from "./client";
import { trackEvent, trackPageView } from "./analytics";
import { detectAdBlock, isAdblockGateEnabled } from "./adblock";
import { AdSlot } from "./components/AdSlot";
import { DISPLAY_PLATFORMS, PlatformIcon } from "./components/PlatformIcons";
import { LegalView } from "./LegalPages";
import {
  DEFAULT_LANG,
  detectPreferredBrowserLang,
  formatRelativeTime,
  isSupportedLang,
  LANG_STORAGE_KEY,
  normalizeLang,
  persistLang,
  platformLabel,
  readCookieLang,
  readQueryLang,
  readSavedLang,
  type Lang
} from "./i18n";
import {
  buildItemPath,
  buildRoutePath,
  parseRoute,
  SEO_PLATFORMS,
  type ParsedRoute
} from "./routes";
import { applySeoMetaToDocument, buildSeoMeta } from "./seo";
import {
  exportHistoryJSON,
  HISTORY_STORAGE_KEY,
  loadHistory,
  saveHistory,
  upsertHistory,
  type HistoryItem
} from "./history";
import {
  MediaKind,
  type GetStatsResponse,
  type MediaAsset,
  type ParseResponse
} from "./gen/mediakit/v1/media_pb";

const DEFAULT_VISIBLE_HISTORY = 8;

const VideoPreviewPlayer = lazy(() => import("./components/VideoPreviewPlayer"));
const AudioPreviewPlayer = lazy(() => import("./components/AudioPreviewPlayer"));

interface AppProps {
  initialPath?: string;
}

interface FeatureItem {
  title: string;
  desc: string;
}

interface FaqItem {
  q: string;
  a: string;
}

function formatSize(bytes: bigint): string {
  const n = Number(bytes);
  if (!n || n <= 0) return "";
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

function formatDuration(sec: bigint | number): string {
  const s = Number(sec);
  if (!s || s <= 0) return "";
  const m = Math.floor(s / 60);
  const r = s % 60;
  return `${m}:${String(r).padStart(2, "0")}`;
}

function resolveHref(asset: MediaAsset): string {
  return asset.preferProxy && asset.proxyUrl
    ? asset.proxyUrl
    : asset.directUrl || asset.proxyUrl;
}

function resolvePreviewHref(asset: MediaAsset): string {
  const href = resolveHref(asset);
  if (!href) return href;
  if (href.includes("/stream?") && !href.includes("inline=")) {
    return `${href}&inline=1`;
  }
  return href;
}

function isPlainLeftClick(e: MouseEvent<HTMLAnchorElement>): boolean {
  return e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey;
}

export function App({ initialPath }: AppProps) {
  const { t, i18n } = useTranslation();

  const [route, setRoute] = useState<ParsedRoute>(() => {
    const pathname =
      initialPath ?? (typeof window !== "undefined" ? window.location.pathname : "/");
    return parseRoute(pathname);
  });

  const lang: Lang = normalizeLang(i18n.resolvedLanguage || i18n.language, DEFAULT_LANG);

  const [input, setInput] = useState("");
  const [loading, setLoading] = useState(false);
  const [loadingItem, setLoadingItem] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<ParseResponse | null>(null);
  const [stats, setStats] = useState<GetStatsResponse | null>(null);
  // Start empty during SSR + initial hydration, then hydrate from localStorage on mount.
  const [history, setHistory] = useState<HistoryItem[]>([]);
  const [historyFilter, setHistoryFilter] = useState<"all" | "pinned">("all");
  const [historyQuery, setHistoryQuery] = useState("");
  const [historyExpanded, setHistoryExpanded] = useState(false);
  const [showPreview, setShowPreview] = useState(true);
  const [adblockModalOpen, setAdblockModalOpen] = useState(false);
  const [adblockChecking, setAdblockChecking] = useState(false);
  const [adblockStillBlocked, setAdblockStillBlocked] = useState(false);
  const [pendingParseInput, setPendingParseInput] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const loadedShortIdRef = useRef<string | null>(null);

  // Reconcile client-side language state on unprefixed routes (e.g. "/" or "/item/...").
  // Edge Worker already serves the negotiated language via Cookie > Accept-Language, so
  // this only migrates legacy localStorage-only clients into the Cookie or handles local dev.
  useEffect(() => {
    if (route.lang !== null) return;

    const queryLang = readQueryLang();
    if (queryLang) {
      if (queryLang !== lang) {
        void i18n.changeLanguage(queryLang);
      }
      return;
    }

    const saved = readSavedLang();
    if (saved) {
      if (readCookieLang() !== saved) {
        persistLang(saved);
      }
      if (saved !== lang) {
        void i18n.changeLanguage(saved);
      }
      return;
    }

    const ssrLang =
      typeof document !== "undefined"
        ? document.getElementById("root")?.getAttribute("data-ssr-lang")
        : null;
    if (!isSupportedLang(ssrLang)) {
      const preferred = detectPreferredBrowserLang();
      if (preferred !== lang) {
        void i18n.changeLanguage(preferred);
      }
    }
    // Only run once on initial mount so manual switching isn't overridden.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Load client-only localStorage history, stats, and listeners after mount.
  useEffect(() => {
    setHistory(loadHistory());

    mediaClient
      .getStats({})
      .then((res) => setStats(res))
      .catch(() => {});

    const onPop = () => {
      const next = parseRoute(window.location.pathname);
      setRoute(next);
      if (next.page !== "item") {
        loadedShortIdRef.current = null;
        setResult(null);
        setError(null);
        setShowPreview(false);
      }
      if (next.lang) {
        void i18n.changeLanguage(next.lang);
      }
    };
    const onStorage = (e: StorageEvent) => {
      if (e.key === HISTORY_STORAGE_KEY) {
        setHistory(loadHistory());
      } else if (e.key === LANG_STORAGE_KEY && isSupportedLang(e.newValue)) {
        void i18n.changeLanguage(e.newValue);
      }
    };
    window.addEventListener("popstate", onPop);
    window.addEventListener("storage", onStorage);
    return () => {
      window.removeEventListener("popstate", onPop);
      window.removeEventListener("storage", onStorage);
    };
  }, [i18n]);

  // Resolve /item/{platform}/{shortId} automatically on direct load, refresh, or history navigation.
  useEffect(() => {
    if (route.page !== "item") {
      setLoadingItem(false);
      return;
    }
    if (loadedShortIdRef.current === route.shortId && result?.shortId === route.shortId) {
      return;
    }

    let cancelled = false;
    setLoadingItem(true);
    setError(null);
    setShowPreview(true);

    mediaClient
      .getMedia({ shortId: route.shortId })
      .then((resp) => {
        if (cancelled) return;
        loadedShortIdRef.current = resp.shortId || route.shortId;
        setResult(resp);
        if (resp.normalizedUrl) {
          setInput(resp.normalizedUrl);
        }
        // Normalize URL to canonical /item/{platform}/{shortId} (no language prefix).
        const canonicalItemPath = buildItemPath(resp.platform, resp.shortId || route.shortId);
        if (typeof window !== "undefined" && window.location.pathname !== canonicalItemPath) {
          window.history.replaceState({}, "", canonicalItemPath);
          setRoute({
            page: "item",
            platform: resp.platform,
            shortId: resp.shortId || route.shortId,
            lang: null
          });
        }
      })
      .catch((err) => {
        if (cancelled) return;
        setResult(null);
        if (err instanceof ConnectError && err.code === Code.NotFound) {
          setError(t("common.itemNotFound"));
          return;
        }
        let msg = err instanceof Error ? err.message : String(err);
        if (err instanceof ConnectError) {
          const reqId = err.metadata.get("x-request-id") || err.metadata.get("x-trace-id");
          if (reqId) msg = `${msg} (Ref: ${reqId})`;
        }
        setError(msg);
      })
      .finally(() => {
        if (!cancelled) setLoadingItem(false);
      });

    return () => {
      cancelled = true;
    };
  }, [route, result?.shortId, t]);

  // Keep <title>, <meta>, robots, canonical, hreflang, JSON-LD, and GA4 page_view in sync.
  useEffect(() => {
    const meta = buildSeoMeta(
      route,
      lang,
      t,
      import.meta.env.VITE_SITE_URL,
      route.page === "item" ? result?.title : undefined
    );
    applySeoMetaToDocument(meta);
    if (typeof window !== "undefined") {
      trackPageView(window.location.pathname, meta.title);
    }
  }, [route, lang, t, result?.title]);

  function navigateTo(nextPath: string, nextLang?: Lang) {
    if (typeof window !== "undefined" && window.location.pathname !== nextPath) {
      window.history.pushState({}, "", nextPath);
    }
    const parsed = parseRoute(nextPath);
    setRoute(parsed);
    if (nextLang && nextLang !== lang) {
      void i18n.changeLanguage(nextLang);
    }
    if (parsed.page !== "item") {
      loadedShortIdRef.current = null;
      setResult(null);
      setError(null);
      setShowPreview(false);
    }
    if (typeof window !== "undefined") {
      window.scrollTo({ top: 0, behavior: "smooth" });
    }
  }

  function handleSpaLink(nextPath: string) {
    return (e: MouseEvent<HTMLAnchorElement>) => {
      if (!isPlainLeftClick(e)) return;
      e.preventDefault();
      navigateTo(nextPath);
    };
  }

  function selectLang(next: Lang) {
    persistLang(next);
    void i18n.changeLanguage(next);
    // Keep "/" and "/item/{platform}/{id}" clean without adding a /zh/ prefix.
    // Only rewrite URL when the user is on an explicitly language-prefixed SEO route.
    if (route.lang !== null && route.page !== "item") {
      const nextPath = buildRoutePath(route, next);
      if (typeof window !== "undefined" && window.location.pathname !== nextPath) {
        window.history.pushState({}, "", nextPath);
      }
      setRoute(parseRoute(nextPath));
    }
  }

  async function runParse(raw: string, skipAdblockCheck = false) {
    const trimmed = raw.trim();
    if (!trimmed) return;

    if (!skipAdblockCheck && isAdblockGateEnabled()) {
      const check = await detectAdBlock();
      if (check.blocked) {
        setPendingParseInput(trimmed);
        setAdblockStillBlocked(false);
        setAdblockModalOpen(true);
        trackEvent("adblock_blocked", { reason: check.reason });
        return;
      }
    }

    setLoading(true);
    setError(null);
    setShowPreview(true);
    try {
      const resp = await mediaClient.parse({ rawInput: trimmed });
      loadedShortIdRef.current = resp.shortId || null;
      setResult(resp);
      trackEvent("parse_success", { platform: resp.platform, assets: resp.assets.length });

      const imageCount = resp.assets.filter((a) => a.mimeType.startsWith("image/")).length;
      const isGallery =
        resp.kind === MediaKind.IMAGE_GALLERY ||
        (imageCount > 0 && imageCount === resp.assets.length);
      const nextHistory = upsertHistory(history, {
        id: resp.normalizedUrl || trimmed,
        shortId: resp.shortId || undefined,
        rawUrl: trimmed,
        title: resp.title || trimmed,
        author: resp.author || "",
        platform: resp.platform || "generic",
        durationSeconds: Number(resp.durationSeconds || 0n),
        assetCount: resp.assets.length,
        isGallery
      });
      setHistory(nextHistory);

      if (resp.shortId && typeof window !== "undefined") {
        const itemPath = buildItemPath(resp.platform, resp.shortId);
        if (window.location.pathname !== itemPath) {
          window.history.pushState({}, "", itemPath);
        }
        setRoute({
          page: "item",
          platform: resp.platform,
          shortId: resp.shortId,
          lang: null
        });
      }
    } catch (err) {
      let msg = err instanceof Error ? err.message : String(err);
      if (err instanceof ConnectError) {
        if (err.code === Code.ResourceExhausted) {
          const retrySec = Number.parseInt(err.metadata.get("retry-after") || "", 10);
          msg =
            Number.isFinite(retrySec) && retrySec > 0
              ? t("common.rateLimitedSeconds", { seconds: retrySec })
              : t("common.rateLimited");
        }
        const reqId = err.metadata.get("x-request-id") || err.metadata.get("x-trace-id");
        if (reqId) {
          msg = `${msg} (Ref: ${reqId})`;
        }
      }
      setError(msg);
      trackEvent("parse_error", { message: msg.slice(0, 80) });
      setResult(null);
    } finally {
      setLoading(false);
    }
  }

  function onSubmit(e: FormEvent) {
    e.preventDefault();
    void runParse(input);
  }

  async function recheckAdBlockAndContinue() {
    setAdblockChecking(true);
    try {
      const check = await detectAdBlock();
      if (check.blocked) {
        setAdblockStillBlocked(true);
        return;
      }
      setAdblockModalOpen(false);
      setAdblockStillBlocked(false);
      trackEvent("adblock_recovered", {});
      const target = pendingParseInput || input;
      setPendingParseInput(null);
      if (target.trim()) {
        void runParse(target, true);
      }
    } finally {
      setAdblockChecking(false);
    }
  }

  async function onPaste() {
    try {
      const text = await navigator.clipboard.readText();
      if (text) setInput(text);
    } catch {
      // clipboard permission denied
    }
  }

  async function onCopy(id: string, text: string) {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedId(id);
      setTimeout(() => setCopiedId((cur) => (cur === id ? null : cur)), 1500);
    } catch {
      // ignore
    }
  }

  function togglePreview() {
    setShowPreview((prev) => {
      const next = !prev;
      if (next && result) {
        trackEvent("preview_open", { platform: result.platform });
      }
      return next;
    });
  }

  function togglePin(id: string) {
    const next = saveHistory(
      history.map((item) => (item.id === id ? { ...item, pinned: !item.pinned } : item))
    );
    setHistory(next);
  }

  function deleteHistoryItem(id: string) {
    const next = saveHistory(history.filter((item) => item.id !== id));
    setHistory(next);
  }

  function clearAllHistory() {
    if (!window.confirm(t("common.historyConfirmClear"))) return;
    setHistory([]);
    setHistoryQuery("");
    setHistoryFilter("all");
    setHistoryExpanded(false);
    try {
      localStorage.removeItem(HISTORY_STORAGE_KEY);
    } catch {
      // ignore
    }
  }

  const pinnedCount = useMemo(() => history.filter((h) => h.pinned).length, [history]);
  const filteredHistory = useMemo(() => {
    const q = historyQuery.trim().toLowerCase();
    return history.filter((item) => {
      if (historyFilter === "pinned" && !item.pinned) return false;
      if (!q) return true;
      const pLabel = platformLabel(t, item.platform).toLowerCase();
      return (
        item.title.toLowerCase().includes(q) ||
        item.author.toLowerCase().includes(q) ||
        item.platform.toLowerCase().includes(q) ||
        pLabel.includes(q) ||
        item.rawUrl.toLowerCase().includes(q)
      );
    });
  }, [history, historyFilter, historyQuery, t]);

  const showAllHistory =
    historyExpanded || historyQuery.trim().length > 0 || historyFilter === "pinned";
  const visibleHistory = showAllHistory
    ? filteredHistory
    : filteredHistory.slice(0, DEFAULT_VISIBLE_HISTORY);

  const imageAssets = result?.assets.filter((a) => a.mimeType.startsWith("image/")) ?? [];
  const mediaAssets = result?.assets.filter((a) => !a.mimeType.startsWith("image/")) ?? [];
  const primaryVideo = mediaAssets.find((a) => a.mimeType.startsWith("video/"));
  const primaryAudio = mediaAssets.find((a) => a.mimeType.startsWith("audio/"));

  // Keep "/" clean when user is on "/" or "/item/...", and keep "/{lang}" when on SEO routes.
  const homeHref = route.lang ? buildRoutePath({ page: "home" }, lang) : "/";
  const privacyHref = buildRoutePath({ page: "legal", legal: "privacy" }, lang);
  const termsHref = buildRoutePath({ page: "legal", legal: "terms" }, lang);
  const dmcaHref = buildRoutePath({ page: "legal", legal: "dmca" }, lang);

  const activePlatform = route.page === "platform" ? route.platform : null;
  const activePlatformName = activePlatform ? platformLabel(t, activePlatform) : "";

  const heroTitle = activePlatform
    ? t(`platformPages.${activePlatform}.h1`)
    : t("common.headline");
  const heroSubtitle = activePlatform
    ? t(`platformPages.${activePlatform}.subtitle`)
    : t("common.subtitle");
  const inputPlaceholder = activePlatform
    ? t("common.platformPlaceholder", { platform: activePlatformName })
    : t("common.placeholder");

  const features = t("common.features", { returnObjects: true }) as FeatureItem[];
  const commonFaqs = t("common.faqs", { returnObjects: true }) as FaqItem[];
  const platformHighlights = activePlatform
    ? (t(`platformPages.${activePlatform}.highlights`, { returnObjects: true }) as string[])
    : [];
  const howToSteps = activePlatform
    ? (t("common.howToSteps", {
        platform: activePlatformName,
        returnObjects: true
      }) as string[])
    : [];
  const visibleFaqs = activePlatform
    ? [
        ...(t(`platformPages.${activePlatform}.faqs`, { returnObjects: true }) as FaqItem[]),
        ...commonFaqs.slice(0, 2)
      ]
    : commonFaqs;

  const isItemView = route.page === "item";
  const shareUrl =
    result?.shortId && typeof window !== "undefined"
      ? `${window.location.origin}${buildItemPath(result.platform, result.shortId)}`
      : "";

  return (
    <main className="container">
      <nav className="topbar">
        <a href={homeHref} className="brand" onClick={handleSpaLink(homeHref)}>
          <span className="brand-dot" />
          <strong>MediaKit</strong>
        </a>
        <div className="lang-switch" role="group" aria-label="Language">
          {(
            [
              ["zh", "中文"],
              ["en", "EN"],
              ["ja", "日本語"]
            ] as const
          ).map(([code, label]) => (
            <button
              key={code}
              type="button"
              className={lang === code ? "lang-opt active" : "lang-opt"}
              onClick={() => selectLang(code)}
            >
              {label}
            </button>
          ))}
        </div>
      </nav>

      {route.page === "legal" ? (
        <LegalView
          page={route.legal}
          homeHref={homeHref}
          onBack={handleSpaLink(homeHref)}
        />
      ) : (
        <>
          {activePlatform && (
            <nav className="breadcrumb" aria-label="Breadcrumb">
              <a href={homeHref} onClick={handleSpaLink(homeHref)}>
                MediaKit
              </a>
              <span aria-hidden="true">/</span>
              <span aria-current="page">{activePlatformName}</span>
            </nav>
          )}

          {!isItemView && (
            <header className="hero">
              <span className="eyebrow">{t("common.eyebrow")}</span>
              <h1>{heroTitle}</h1>
              <p>{heroSubtitle}</p>
              {stats && stats.totalParses > 0n && (
                <p className="stats-line">
                  {t("common.statsLine", {
                    total: stats.totalParses.toLocaleString(),
                    today: stats.todayParses.toLocaleString()
                  })}
                </p>
              )}
            </header>
          )}

          <form className="search-form" onSubmit={onSubmit}>
            <div className="input-wrap">
              <input
                type="text"
                value={input}
                onChange={(e) => setInput(e.target.value)}
                placeholder={inputPlaceholder}
                disabled={loading}
              />
              {input ? (
                <button type="button" className="ghost-btn" onClick={() => setInput("")}>
                  {t("common.clear")}
                </button>
              ) : (
                <button type="button" className="ghost-btn" onClick={() => void onPaste()}>
                  {t("common.paste")}
                </button>
              )}
            </div>
            <button className="primary-btn" type="submit" disabled={loading || !input.trim()}>
              {loading ? t("common.parsing") : t("common.parse")}
            </button>
          </form>

          {!result && !loadingItem && !isItemView && (
            <section className="platform-showcase" aria-label={t("common.supported")}>
              <div className="platform-showcase-head">
                <span className="platform-showcase-title">{t("common.supported")}</span>
              </div>
              <div className="platform-grid">
                {DISPLAY_PLATFORMS.map((item) => (
                  <span
                    key={item.id}
                    className={
                      activePlatform === item.id ? "platform-pill active" : "platform-pill"
                    }
                  >
                    <PlatformIcon id={item.id} size={20} />
                    <span className="platform-pill-name">{platformLabel(t, item.id)}</span>
                  </span>
                ))}
              </div>
            </section>
          )}

          {error && <div className="error-box">{error}</div>}

          {loadingItem && !result && (
            <section className="card loading-card" aria-busy="true">
              <span className="spinner" aria-hidden="true" />
              <span>{t("common.loadingItem")}</span>
            </section>
          )}

          {result && (
            <section className="card">
              <div className="meta">
                {result.coverUrl && !(showPreview && primaryVideo) && (
                  <img className="cover" src={result.coverUrl} alt={result.title} />
                )}
                <div className="info">
                  <div className="badges">
                    <span className="badge badge-platform">
                      <PlatformIcon id={result.platform} size={16} />
                      <span>{platformLabel(t, result.platform)}</span>
                    </span>
                    {formatDuration(result.durationSeconds) && (
                      <span className="badge muted">
                        {t("common.duration")} {formatDuration(result.durationSeconds)}
                      </span>
                    )}
                  </div>
                  <h2>{result.title}</h2>
                  {result.author && <p className="author">{result.author}</p>}
                  <div className="meta-actions">
                    {(primaryVideo || primaryAudio) && (
                      <button
                        type="button"
                        className="preview-toggle"
                        onClick={togglePreview}
                      >
                        {showPreview ? t("common.hidePreview") : t("common.preview")}
                      </button>
                    )}
                    {shareUrl && (
                      <button
                        type="button"
                        className="ghost-btn share-btn"
                        onClick={() => {
                          trackEvent("share_link_copy", { platform: result.platform });
                          void onCopy("share-page", shareUrl);
                        }}
                      >
                        {copiedId === "share-page"
                          ? t("common.shareCopied")
                          : t("common.shareLink")}
                      </button>
                    )}
                  </div>
                </div>
              </div>

              {showPreview && primaryVideo && (
                <div className="player-wrap">
                  <Suspense
                    fallback={
                      <div className="player-fallback" role="status">
                        <span className="spinner" aria-hidden="true" />
                        <span>{t("common.playerLoading")}</span>
                      </div>
                    }
                  >
                    <VideoPreviewPlayer
                      src={resolvePreviewHref(primaryVideo)}
                      downloadHref={resolveHref(primaryVideo)}
                      mimeType={primaryVideo.mimeType}
                      title={result.title}
                      poster={result.coverUrl || undefined}
                      lang={lang}
                    />
                  </Suspense>
                </div>
              )}

              {showPreview && !primaryVideo && primaryAudio && (
                <div className="player-wrap">
                  <Suspense
                    fallback={
                      <div className="audio-status" role="status">
                        <span className="spinner sm" aria-hidden="true" />
                        <span>{t("common.playerLoading")}</span>
                      </div>
                    }
                  >
                    <AudioPreviewPlayer
                      src={resolvePreviewHref(primaryAudio)}
                      downloadHref={resolveHref(primaryAudio)}
                      title={result.title}
                      lang={lang}
                    />
                  </Suspense>
                </div>
              )}

              {result.pages.length > 1 && (
                <div className="parts-section">
                  <div className="parts-head">
                    <h3>
                      {t("common.parts")} ({result.pages.length})
                    </h3>
                  </div>
                  <div className="parts-list">
                    {result.pages.map((p) => {
                      const active = p.index === result.activePage;
                      return (
                        <button
                          key={p.index}
                          type="button"
                          className={active ? "part-chip active" : "part-chip"}
                          disabled={loading || active}
                          onClick={() => {
                            setInput(p.url);
                            void runParse(p.url);
                          }}
                        >
                          <span className="part-index">P{p.index}</span>
                          <span className="part-title">{p.title}</span>
                          {formatDuration(p.durationSeconds) && (
                            <small>{formatDuration(p.durationSeconds)}</small>
                          )}
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}

              {mediaAssets.length > 0 && (
                <div className="assets">
                  {mediaAssets.map((asset) => {
                    const href = resolveHref(asset);
                    return (
                      <div key={asset.id} className="asset-card">
                        <div className="asset-head">
                          <strong>{asset.label || asset.extension.toUpperCase()}</strong>
                          <small>
                            {asset.extension.toUpperCase()}
                            {formatSize(asset.sizeBytes) ? ` · ${formatSize(asset.sizeBytes)}` : ""}
                          </small>
                        </div>
                        <div className="asset-actions">
                          <a
                            className="btn-dl"
                            href={href}
                            target="_blank"
                            rel="noreferrer"
                            onClick={() =>
                              trackEvent("download_click", {
                                platform: result.platform,
                                ext: asset.extension
                              })
                            }
                          >
                            {t("common.download")}
                          </a>
                          <button
                            type="button"
                            className="btn-copy"
                            onClick={() => {
                              trackEvent("copy_link", { platform: result.platform });
                              void onCopy(asset.id, href);
                            }}
                          >
                            {copiedId === asset.id ? t("common.copied") : t("common.copy")}
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}

              {(result.kind === MediaKind.IMAGE_GALLERY || imageAssets.length > 0) && (
                <div className="gallery-section">
                  <div className="gallery-head">
                    <h3>
                      {t("common.gallery")} ({imageAssets.length})
                    </h3>
                    {imageAssets.length > 1 && (
                      <button
                        type="button"
                        className="ghost-btn"
                        onClick={() =>
                          imageAssets.forEach((img) =>
                            window.open(resolveHref(img), "_blank", "noopener")
                          )
                        }
                      >
                        {t("common.openAll")}
                      </button>
                    )}
                  </div>
                  <div className="gallery-grid">
                    {imageAssets.map((img) => {
                      const href = resolveHref(img);
                      return (
                        <a
                          key={img.id}
                          className="gallery-item"
                          href={href}
                          target="_blank"
                          rel="noreferrer"
                        >
                          <img src={href} alt={img.label} loading="lazy" />
                          <span>{img.label}</span>
                        </a>
                      );
                    })}
                  </div>
                </div>
              )}
            </section>
          )}

          {history.length > 0 && (
            <section className="history">
              <div className="history-head">
                <div>
                  <h3>
                    {t("common.historyTitle")}{" "}
                    <span className="history-count">({history.length})</span>
                  </h3>
                  <p className="history-note">{t("common.historyNote")}</p>
                </div>
                <div className="history-toolbar">
                  <button
                    type="button"
                    className="ghost-btn"
                    onClick={() => exportHistoryJSON(history)}
                  >
                    {t("common.historyExport")}
                  </button>
                  <button type="button" className="ghost-btn danger" onClick={clearAllHistory}>
                    {t("common.historyClear")}
                  </button>
                </div>
              </div>

              <div className="history-controls">
                <div className="history-tabs" role="tablist">
                  <button
                    type="button"
                    className={historyFilter === "all" ? "tab-btn active" : "tab-btn"}
                    onClick={() => setHistoryFilter("all")}
                  >
                    {t("common.historyAll")} ({history.length})
                  </button>
                  <button
                    type="button"
                    className={historyFilter === "pinned" ? "tab-btn active" : "tab-btn"}
                    onClick={() => setHistoryFilter("pinned")}
                  >
                    ★ {t("common.historyPinned")} ({pinnedCount})
                  </button>
                </div>
                {history.length > 4 && (
                  <input
                    type="search"
                    className="history-search"
                    value={historyQuery}
                    onChange={(e) => setHistoryQuery(e.target.value)}
                    placeholder={t("common.historySearch")}
                  />
                )}
              </div>

              {visibleHistory.length === 0 ? (
                <p className="history-empty">{t("common.historyEmptyFilter")}</p>
              ) : (
                <div className="history-list">
                  {visibleHistory.map((item) => {
                    const dur = formatDuration(item.durationSeconds);
                    const countLabel =
                      item.assetCount > 0
                        ? item.isGallery
                          ? t("common.imagesCount", { count: item.assetCount })
                          : t("common.filesCount", { count: item.assetCount })
                        : "";
                    const copyKey = `hist:${item.id}`;
                    return (
                      <div
                        key={item.id}
                        className={item.pinned ? "history-row pinned" : "history-row"}
                      >
                        <button
                          type="button"
                          className="history-main"
                          onClick={() => {
                            if (item.shortId) {
                              navigateTo(buildItemPath(item.platform, item.shortId));
                            } else {
                              setInput(item.rawUrl);
                              window.scrollTo({ top: 0, behavior: "smooth" });
                              void runParse(item.rawUrl);
                            }
                          }}
                        >
                          <div className="history-row-top">
                            <span className="badge">{platformLabel(t, item.platform)}</span>
                            <span className="history-title">{item.title}</span>
                          </div>
                          <div className="history-sub">
                            {item.author && <span>{item.author}</span>}
                            {dur && <span>{dur}</span>}
                            {countLabel && <span>{countLabel}</span>}
                            <span>{formatRelativeTime(item.ts, lang, t)}</span>
                          </div>
                        </button>
                        <div className="history-actions">
                          <button
                            type="button"
                            className={item.pinned ? "icon-btn active" : "icon-btn"}
                            title={
                              item.pinned ? t("common.historyUnpin") : t("common.historyPin")
                            }
                            onClick={() => togglePin(item.id)}
                          >
                            {item.pinned ? "★" : "☆"}
                          </button>
                          <button
                            type="button"
                            className="icon-btn"
                            title={t("common.historyCopyUrl")}
                            onClick={() => void onCopy(copyKey, item.rawUrl)}
                          >
                            {copiedId === copyKey ? "✓" : "⧉"}
                          </button>
                          <button
                            type="button"
                            className="icon-btn danger"
                            title={t("common.historyDelete")}
                            onClick={() => deleteHistoryItem(item.id)}
                          >
                            ×
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}

              {!historyQuery.trim() &&
                historyFilter === "all" &&
                filteredHistory.length > DEFAULT_VISIBLE_HISTORY && (
                  <button
                    type="button"
                    className="history-more-btn"
                    onClick={() => setHistoryExpanded((v) => !v)}
                  >
                    {historyExpanded
                      ? t("common.historyCollapse")
                      : t("common.historyShowAll", { count: filteredHistory.length })}
                  </button>
                )}
            </section>
          )}

          {!result && !loadingItem && !isItemView && (
            <>
              {activePlatform ? (
                <>
                  <section className="platform-highlights">
                    {platformHighlights.map((text, idx) => (
                      <div key={idx} className="feature-card">
                        <span className="step-badge">0{idx + 1}</span>
                        <p>{text}</p>
                      </div>
                    ))}
                  </section>

                  <section className="howto-section">
                    <h2>{t("common.howToTitle", { platform: activePlatformName })}</h2>
                    <ol className="howto-list">
                      {howToSteps.map((step, idx) => (
                        <li key={idx}>{step}</li>
                      ))}
                    </ol>
                  </section>
                </>
              ) : (
                <section className="features">
                  {features.map((f) => (
                    <div key={f.title} className="feature-card">
                      <h3>{f.title}</h3>
                      <p>{f.desc}</p>
                    </div>
                  ))}
                </section>
              )}

              <AdSlot
                slot={import.meta.env.VITE_ADSENSE_SLOT_MAIN}
                routeKey={`${route.page}:${activePlatform ?? "home"}:${lang}`}
              />

              <section className="faq">
                <h2>{t("common.faqTitle")}</h2>
                <div className="faq-list">
                  {visibleFaqs.map((item) => (
                    <details key={item.q} className="faq-item">
                      <summary>{item.q}</summary>
                      <p>{item.a}</p>
                    </details>
                  ))}
                </div>
              </section>

              <section className="free-service-banner" aria-label={t("common.freeService.title")}>
                <div className="free-service-head">
                  <span className="free-service-badge">{t("common.freeService.title")}</span>
                  <ul className="free-service-perks">
                    {(t("common.freeService.perks", { returnObjects: true }) as string[]).map(
                      (perk) => (
                        <li key={perk}>{perk}</li>
                      )
                    )}
                  </ul>
                </div>
                <p className="free-service-note">{t("common.freeService.adNotice")}</p>
              </section>

              <nav className="platform-guides" aria-label={t("common.platformGuides")}>
                <span className="platform-guides-label">{t("common.platformGuides")}</span>
                <div className="platform-guides-list">
                  {activePlatform && (
                    <a
                      href={homeHref}
                      className="platform-guide-link"
                      onClick={handleSpaLink(homeHref)}
                    >
                      {t("common.allPlatforms")}
                    </a>
                  )}
                  {SEO_PLATFORMS.map((pid) => {
                    const href = buildRoutePath({ page: "platform", platform: pid }, lang);
                    const isActive = activePlatform === pid;
                    return (
                      <a
                        key={pid}
                        href={href}
                        className={isActive ? "platform-guide-link active" : "platform-guide-link"}
                        aria-current={isActive ? "page" : undefined}
                        onClick={handleSpaLink(href)}
                      >
                        {platformLabel(t, pid)}
                      </a>
                    );
                  })}
                </div>
              </nav>
            </>
          )}
        </>
      )}

      <footer className="footer">
        <div className="footer-brand">
          <span>© {new Date().getFullYear()} MediaKit</span>
          <span
            className="version-tag"
            title={__APP_COMMIT__ ? `v${__APP_VERSION__} (${__APP_COMMIT__})` : `v${__APP_VERSION__}`}
          >
            v{__APP_VERSION__}
          </span>
        </div>
        <div className="footer-links">
          <a href={privacyHref} onClick={handleSpaLink(privacyHref)}>
            {t("common.footer.privacy")}
          </a>
          <a href={termsHref} onClick={handleSpaLink(termsHref)}>
            {t("common.footer.terms")}
          </a>
          <a href={dmcaHref} onClick={handleSpaLink(dmcaHref)}>
            {t("common.footer.dmca")}
          </a>
        </div>
      </footer>

      {adblockModalOpen && (
        <div
          className="modal-backdrop"
          role="dialog"
          aria-modal="true"
          aria-labelledby="adblock-modal-title"
        >
          <div className="modal-card">
            <div className="modal-icon" aria-hidden="true">
              !
            </div>
            <h2 id="adblock-modal-title">{t("common.adblockTitle")}</h2>
            <p className="modal-desc">{t("common.adblockDesc")}</p>
            <p className="modal-hint">{t("common.adblockHint")}</p>
            {adblockStillBlocked && (
              <div className="modal-warn" role="alert">
                {t("common.adblockStillBlocked")}
              </div>
            )}
            <div className="modal-actions">
              <button
                type="button"
                className="primary-btn modal-primary"
                disabled={adblockChecking}
                onClick={() => void recheckAdBlockAndContinue()}
              >
                {adblockChecking ? t("common.adblockChecking") : t("common.adblockRetry")}
              </button>
              <button
                type="button"
                className="ghost-btn"
                onClick={() => {
                  setAdblockModalOpen(false);
                  setAdblockStillBlocked(false);
                  setPendingParseInput(null);
                }}
              >
                {t("common.adblockCancel")}
              </button>
            </div>
          </div>
        </div>
      )}
    </main>
  );
}
