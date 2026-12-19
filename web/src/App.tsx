import { FormEvent, useEffect, useMemo, useState } from "react";
import { ConnectError } from "@connectrpc/connect";
import { mediaClient } from "./client";
import { trackEvent } from "./analytics";
import { LegalView, type LegalPage } from "./LegalPages";
import {
  detectInitialLang,
  formatRelativeTime,
  htmlLangCode,
  I18N,
  platformLabel,
  saveLang,
  type Lang
} from "./i18n";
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
  type ParseResponse,
  type PlatformInfo
} from "./gen/mediakit/v1/media_pb";

const DEFAULT_VISIBLE_HISTORY = 8;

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

function detectLegalPage(pathname: string): LegalPage | null {
  const clean = pathname.replace(/\/+$/, "").toLowerCase();
  if (clean === "/privacy") return "privacy";
  if (clean === "/terms") return "terms";
  if (clean === "/dmca") return "dmca";
  return null;
}

export function App() {
  const [lang, setLang] = useState<Lang>(() => detectInitialLang());
  const [legalPage, setLegalPage] = useState<LegalPage | null>(() =>
    detectLegalPage(window.location.pathname)
  );
  const [input, setInput] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<ParseResponse | null>(null);
  const [platforms, setPlatforms] = useState<PlatformInfo[]>([]);
  const [stats, setStats] = useState<GetStatsResponse | null>(null);
  const [history, setHistory] = useState<HistoryItem[]>(() => loadHistory());
  const [historyFilter, setHistoryFilter] = useState<"all" | "pinned">("all");
  const [historyQuery, setHistoryQuery] = useState("");
  const [historyExpanded, setHistoryExpanded] = useState(false);
  const [showPreview, setShowPreview] = useState(false);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const t = I18N[lang];

  function selectLang(next: Lang) {
    setLang(next);
    saveLang(next);
  }

  useEffect(() => {
    document.documentElement.lang = htmlLangCode(lang);
  }, [lang]);

  useEffect(() => {
    const onPop = () => setLegalPage(detectLegalPage(window.location.pathname));
    const onStorage = (e: StorageEvent) => {
      if (e.key === HISTORY_STORAGE_KEY) {
        setHistory(loadHistory());
      }
    };
    window.addEventListener("popstate", onPop);
    window.addEventListener("storage", onStorage);
    return () => {
      window.removeEventListener("popstate", onPop);
      window.removeEventListener("storage", onStorage);
    };
  }, []);

  function navigateLegal(page: LegalPage | null) {
    const nextPath = page ? `/${page}` : "/";
    window.history.pushState({}, "", nextPath);
    setLegalPage(page);
    window.scrollTo({ top: 0, behavior: "smooth" });
  }

  useEffect(() => {
    mediaClient
      .listPlatforms({})
      .then((res) => setPlatforms(res.platforms.filter((p) => p.id !== "youtube")))
      .catch(() => {});
    mediaClient
      .getStats({})
      .then((res) => setStats(res))
      .catch(() => {});
  }, []);

  async function runParse(raw: string) {
    const trimmed = raw.trim();
    if (!trimmed) return;
    setLoading(true);
    setError(null);
    setShowPreview(false);
    try {
      const resp = await mediaClient.parse({ rawInput: trimmed });
      setResult(resp);
      trackEvent("parse_success", { platform: resp.platform, assets: resp.assets.length });

      const imageCount = resp.assets.filter((a) => a.mimeType.startsWith("image/")).length;
      const isGallery = resp.kind === MediaKind.IMAGE_GALLERY || (imageCount > 0 && imageCount === resp.assets.length);
      const nextHistory = upsertHistory(history, {
        id: resp.normalizedUrl || trimmed,
        rawUrl: trimmed,
        title: resp.title || trimmed,
        author: resp.author || "",
        platform: resp.platform || "generic",
        durationSeconds: Number(resp.durationSeconds || 0n),
        assetCount: resp.assets.length,
        isGallery
      });
      setHistory(nextHistory);
    } catch (err) {
      let msg = err instanceof Error ? err.message : String(err);
      if (err instanceof ConnectError) {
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

  async function onPaste() {
    try {
      const text = await navigator.clipboard.readText();
      if (text) setInput(text);
    } catch {
      // clipboard permission denied
    }
  }

  async function onCopy(id: string, url: string) {
    try {
      await navigator.clipboard.writeText(url);
      setCopiedId(id);
      setTimeout(() => setCopiedId((cur) => (cur === id ? null : cur)), 1500);
    } catch {
      // ignore
    }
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
    if (!window.confirm(t.historyConfirmClear)) return;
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
      const pLabel = platformLabel(item.platform, lang).toLowerCase();
      return (
        item.title.toLowerCase().includes(q) ||
        item.author.toLowerCase().includes(q) ||
        item.platform.toLowerCase().includes(q) ||
        pLabel.includes(q) ||
        item.rawUrl.toLowerCase().includes(q)
      );
    });
  }, [history, historyFilter, historyQuery, lang]);

  const showAllHistory = historyExpanded || historyQuery.trim().length > 0 || historyFilter === "pinned";
  const visibleHistory = showAllHistory
    ? filteredHistory
    : filteredHistory.slice(0, DEFAULT_VISIBLE_HISTORY);

  const imageAssets = result?.assets.filter((a) => a.mimeType.startsWith("image/")) ?? [];
  const mediaAssets = result?.assets.filter((a) => !a.mimeType.startsWith("image/")) ?? [];
  const primaryVideo = mediaAssets.find((a) => a.mimeType.startsWith("video/"));
  const primaryAudio = mediaAssets.find((a) => a.mimeType.startsWith("audio/"));

  return (
    <main className="container">
      <nav className="topbar">
        <button type="button" className="brand" onClick={() => navigateLegal(null)}>
          <span className="brand-dot" />
          <strong>MediaKit</strong>
        </button>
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

      {legalPage ? (
        <LegalView page={legalPage} lang={lang} onBack={() => navigateLegal(null)} />
      ) : (
        <>
          <header className="hero">
            <span className="eyebrow">{t.eyebrow}</span>
            <h1>{t.headline}</h1>
            <p>{t.subtitle}</p>
            {stats && stats.totalParses > 0n && (
              <p className="stats-line">
                {t.statsLine(stats.totalParses.toLocaleString(), stats.todayParses.toLocaleString())}
              </p>
            )}
          </header>

          <form className="search-form" onSubmit={onSubmit}>
            <div className="input-wrap">
              <input
                type="text"
                value={input}
                onChange={(e) => setInput(e.target.value)}
                placeholder={t.placeholder}
                disabled={loading}
              />
              {input ? (
                <button type="button" className="ghost-btn" onClick={() => setInput("")}>
                  {t.clear}
                </button>
              ) : (
                <button type="button" className="ghost-btn" onClick={() => void onPaste()}>
                  {t.paste}
                </button>
              )}
            </div>
            <button className="primary-btn" type="submit" disabled={loading || !input.trim()}>
              {loading ? t.parsing : t.parse}
            </button>
          </form>

          {platforms.length > 0 && (
            <div className="platform-bar" aria-label={t.supported}>
              {platforms.map((p) => (
                <span key={p.id} className="chip">
                  {platformLabel(p.id, lang, p.displayName)}
                </span>
              ))}
            </div>
          )}

          {error && <div className="error-box">{error}</div>}

          {result && (
            <section className="card">
              <div className="meta">
                {result.coverUrl && (
                  <img className="cover" src={result.coverUrl} alt={result.title} />
                )}
                <div className="info">
                  <div className="badges">
                    <span className="badge">{platformLabel(result.platform, lang)}</span>
                    {formatDuration(result.durationSeconds) && (
                      <span className="badge muted">
                        {t.duration} {formatDuration(result.durationSeconds)}
                      </span>
                    )}
                  </div>
                  <h2>{result.title}</h2>
                  {result.author && <p className="author">{result.author}</p>}
                  {(primaryVideo || primaryAudio) && (
                    <button
                      type="button"
                      className="preview-toggle"
                      onClick={() => setShowPreview((v) => !v)}
                    >
                      {showPreview ? t.hidePreview : t.preview}
                    </button>
                  )}
                </div>
              </div>

              {showPreview && primaryVideo && (
                <div className="player-wrap">
                  <video
                    className="video-player"
                    controls
                    poster={result.coverUrl || undefined}
                    src={resolveHref(primaryVideo)}
                  />
                </div>
              )}

              {showPreview && !primaryVideo && primaryAudio && (
                <div className="player-wrap">
                  <audio className="audio-player" controls src={resolveHref(primaryAudio)} />
                </div>
              )}

              {result.pages.length > 1 && (
                <div className="parts-section">
                  <div className="parts-head">
                    <h3>
                      {t.parts} ({result.pages.length})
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
                            {t.download}
                          </a>
                          <button
                            type="button"
                            className="btn-copy"
                            onClick={() => {
                              trackEvent("copy_link", { platform: result.platform });
                              void onCopy(asset.id, href);
                            }}
                          >
                            {copiedId === asset.id ? t.copied : t.copy}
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
                      {t.gallery} ({imageAssets.length})
                    </h3>
                    {imageAssets.length > 1 && (
                      <button
                        type="button"
                        className="ghost-btn"
                        onClick={() =>
                          imageAssets.forEach((img) => window.open(resolveHref(img), "_blank", "noopener"))
                        }
                      >
                        {t.openAll}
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
                    {t.historyTitle} <span className="history-count">({history.length})</span>
                  </h3>
                  <p className="history-note">{t.historyNote}</p>
                </div>
                <div className="history-toolbar">
                  <button
                    type="button"
                    className="ghost-btn"
                    onClick={() => exportHistoryJSON(history)}
                  >
                    {t.historyExport}
                  </button>
                  <button type="button" className="ghost-btn danger" onClick={clearAllHistory}>
                    {t.historyClear}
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
                    {t.historyAll} ({history.length})
                  </button>
                  <button
                    type="button"
                    className={historyFilter === "pinned" ? "tab-btn active" : "tab-btn"}
                    onClick={() => setHistoryFilter("pinned")}
                  >
                    ★ {t.historyPinned} ({pinnedCount})
                  </button>
                </div>
                {history.length > 4 && (
                  <input
                    type="search"
                    className="history-search"
                    value={historyQuery}
                    onChange={(e) => setHistoryQuery(e.target.value)}
                    placeholder={t.historySearch}
                  />
                )}
              </div>

              {visibleHistory.length === 0 ? (
                <p className="history-empty">{t.historyEmptyFilter}</p>
              ) : (
                <div className="history-list">
                  {visibleHistory.map((item) => {
                    const dur = formatDuration(item.durationSeconds);
                    const countLabel =
                      item.assetCount > 0
                        ? item.isGallery
                          ? t.historyImagesCount(item.assetCount)
                          : t.historyTracksCount(item.assetCount)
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
                            setInput(item.rawUrl);
                            window.scrollTo({ top: 0, behavior: "smooth" });
                            void runParse(item.rawUrl);
                          }}
                        >
                          <div className="history-row-top">
                            <span className="badge">{platformLabel(item.platform, lang)}</span>
                            <span className="history-title">{item.title}</span>
                          </div>
                          <div className="history-sub">
                            {item.author && <span>{item.author}</span>}
                            {dur && <span>{dur}</span>}
                            {countLabel && <span>{countLabel}</span>}
                            <span>{formatRelativeTime(item.ts, lang)}</span>
                          </div>
                        </button>
                        <div className="history-actions">
                          <button
                            type="button"
                            className={item.pinned ? "icon-btn active" : "icon-btn"}
                            title={item.pinned ? t.historyUnpin : t.historyPin}
                            onClick={() => togglePin(item.id)}
                          >
                            {item.pinned ? "★" : "☆"}
                          </button>
                          <button
                            type="button"
                            className="icon-btn"
                            title={t.historyCopyUrl}
                            onClick={() => void onCopy(copyKey, item.rawUrl)}
                          >
                            {copiedId === copyKey ? "✓" : "⧉"}
                          </button>
                          <button
                            type="button"
                            className="icon-btn danger"
                            title={t.historyDelete}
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
                      ? t.historyCollapse
                      : t.historyShowAll(filteredHistory.length)}
                  </button>
                )}
            </section>
          )}

          {!result && (
            <>
              <section className="features">
                {t.features.map((f) => (
                  <div key={f.title} className="feature-card">
                    <h3>{f.title}</h3>
                    <p>{f.desc}</p>
                  </div>
                ))}
              </section>

              <section className="faq">
                <h2>{t.faqTitle}</h2>
                <div className="faq-list">
                  {t.faqs.map((item) => (
                    <details key={item.q} className="faq-item">
                      <summary>{item.q}</summary>
                      <p>{item.a}</p>
                    </details>
                  ))}
                </div>
              </section>
            </>
          )}
        </>
      )}

      <footer className="footer">
        <span>© {new Date().getFullYear()} MediaKit</span>
        <div className="footer-links">
          <a
            href="/privacy"
            onClick={(e) => {
              e.preventDefault();
              navigateLegal("privacy");
            }}
          >
            {t.footer.privacy}
          </a>
          <a
            href="/terms"
            onClick={(e) => {
              e.preventDefault();
              navigateLegal("terms");
            }}
          >
            {t.footer.terms}
          </a>
          <a
            href="/dmca"
            onClick={(e) => {
              e.preventDefault();
              navigateLegal("dmca");
            }}
          >
            {t.footer.dmca}
          </a>
        </div>
      </footer>
    </main>
  );
}
