import { FormEvent, useEffect, useState } from "react";
import { ConnectError } from "@connectrpc/connect";
import { mediaClient } from "./client";
import { trackEvent } from "./analytics";
import { LegalView, type LegalPage } from "./LegalPages";
import { MediaKind, type GetStatsResponse, type MediaAsset, type ParseResponse, type PlatformInfo } from "./gen/mediakit/v1/media_pb";

type Lang = "zh" | "en";

interface HistoryItem {
  url: string;
  title: string;
  platform: string;
  ts: number;
}

const HISTORY_KEY = "mediakit_history_v1";

const I18N = {
  zh: {
    eyebrow: "免费 · 免登录 · 无水印",
    headline: "全平台高清视频与图集保存工具",
    subtitle: "粘贴公开分享链接或口令文案，秒级解析原画视频、音频与高清图片，打开即用。",
    placeholder: "粘贴 B站、抖音、小红书、快手、TikTok、X、Instagram 链接或分享文案...",
    paste: "粘贴",
    clear: "清空",
    parse: "立即解析",
    parsing: "解析中...",
    download: "下载",
    copy: "复制链接",
    copied: "已复制",
    preview: "在线预览",
    hidePreview: "收起预览",
    gallery: "高清图集",
    openAll: "打开全部图片",
    parts: "选集",
    history: "最近解析",
    clearHistory: "清空历史",
    supported: "支持平台",
    duration: "时长",
    morePlatforms: "更多站点",
    features: [
      { title: "无水印原画", desc: "自动提取高清无水印视频、原声音乐与无损图集" },
      { title: "即贴即下", desc: "支持直接粘贴 App 分享口令，无需注册登录或安装插件" },
      { title: "多端通用", desc: "手机与电脑浏览器均可在线预览播放、一键保存" }
    ],
    faqTitle: "常见问题",
    faqs: [
      {
        q: "支持哪些内容格式？",
        a: "支持主流社交与短视频平台的公开视频（MP4）、背景音乐/音频（MP3/M4A）以及高清图文画廊，自动提取最高可用画质。"
      },
      {
        q: "需要注册账号或安装浏览器插件吗？",
        a: "完全不需要。直接把 App 里的分享口令或网页链接粘贴进输入框即可，手机和电脑浏览器都能直接使用。"
      },
      {
        q: "为什么个别链接提示无法解析？",
        a: "私密作品、仅粉丝可见内容或已被作者删除的作品无法公开解析；如果遇到短时网络波动，稍后重试即可。"
      },
      {
        q: "下载的文件会保存在你们的服务器上吗？",
        a: "不会。我们不存储任何用户下载的音视频文件，历史记录也只保存在您自己的浏览器本地，可随时清空。"
      }
    ],
    footer: { privacy: "隐私政策", terms: "服务条款", dmca: "版权声明 (DMCA)" }
  },
  en: {
    eyebrow: "Free · No Login · Watermark-Free",
    headline: "Save HD Videos, Audio & Galleries",
    subtitle: "Paste any publicly shared link or copy text to save original-quality media in seconds.",
    placeholder: "Paste a link from Bilibili, Douyin, Xiaohongshu, TikTok, X, Instagram...",
    paste: "Paste",
    clear: "Clear",
    parse: "Parse",
    parsing: "Parsing...",
    download: "Download",
    copy: "Copy Link",
    copied: "Copied",
    preview: "Preview",
    hidePreview: "Hide Preview",
    gallery: "Image Gallery",
    openAll: "Open All Images",
    parts: "Parts",
    history: "Recent",
    clearHistory: "Clear",
    supported: "Supported Platforms",
    duration: "Duration",
    morePlatforms: "More Sites",
    features: [
      { title: "Original Quality", desc: "Save watermark-free HD videos, audio tracks, and full galleries" },
      { title: "Paste & Go", desc: "Works with raw URLs or share copy — no account or extension required" },
      { title: "Every Device", desc: "Preview and download smoothly on desktop and mobile browsers" }
    ],
    faqTitle: "FAQ",
    faqs: [
      {
        q: "What formats are supported?",
        a: "Public videos (MP4), audio tracks (MP3/M4A), and full-resolution image galleries across major social platforms."
      },
      {
        q: "Do I need an account or browser extension?",
        a: "No. Paste the link or app share copy directly in your mobile or desktop browser."
      },
      {
        q: "Why did a link fail to parse?",
        a: "Private, login-only, or deleted posts cannot be accessed. For temporary network hiccups, simply try again."
      },
      {
        q: "Do you store downloaded files on your servers?",
        a: "Never. No media files are archived on our servers, and recent history stays strictly inside your own browser."
      }
    ],
    footer: { privacy: "Privacy Policy", terms: "Terms", dmca: "DMCA" }
  }
} as const;

function formatSize(bytes: bigint): string {
  const n = Number(bytes);
  if (!n || n <= 0) return "";
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

function formatDuration(sec: bigint): string {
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

function loadHistory(): HistoryItem[] {
  try {
    const raw = localStorage.getItem(HISTORY_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.slice(0, 8) : [];
  } catch {
    return [];
  }
}

function detectLegalPage(pathname: string): LegalPage | null {
  const clean = pathname.replace(/\/+$/, "").toLowerCase();
  if (clean === "/privacy") return "privacy";
  if (clean === "/terms") return "terms";
  if (clean === "/dmca") return "dmca";
  return null;
}

export function App() {
  const [lang, setLang] = useState<Lang>("zh");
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
  const [showPreview, setShowPreview] = useState(false);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const t = I18N[lang];

  useEffect(() => {
    const onPop = () => setLegalPage(detectLegalPage(window.location.pathname));
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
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
      const nextHistory: HistoryItem[] = [
        {
          url: resp.normalizedUrl || trimmed,
          title: resp.title || trimmed,
          platform: resp.platform,
          ts: Date.now()
        },
        ...history.filter((h) => h.url !== (resp.normalizedUrl || trimmed))
      ].slice(0, 8);
      setHistory(nextHistory);
      try {
        localStorage.setItem(HISTORY_KEY, JSON.stringify(nextHistory));
      } catch {
        // ignore storage quota errors
      }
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
        <button
          type="button"
          className="lang-btn"
          onClick={() => setLang((l) => (l === "zh" ? "en" : "zh"))}
        >
          {lang === "zh" ? "EN" : "中文"}
        </button>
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
            {lang === "zh"
              ? `已累计完成 ${stats.totalParses.toLocaleString()} 次解析 · 今日 ${stats.todayParses.toLocaleString()} 次`
              : `${stats.totalParses.toLocaleString()} parses served · ${stats.todayParses.toLocaleString()} today`}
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
              {p.id === "generic" ? t.morePlatforms : p.displayName}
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
                <span className="badge">{result.platform}</span>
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

      {history.length > 0 && (
        <section className="history">
          <div className="history-head">
            <h3>{t.history}</h3>
            <button
              type="button"
              className="ghost-btn"
              onClick={() => {
                setHistory([]);
                localStorage.removeItem(HISTORY_KEY);
              }}
            >
              {t.clearHistory}
            </button>
          </div>
          <div className="history-list">
            {history.map((item) => (
              <button
                key={item.url}
                type="button"
                className="history-item"
                onClick={() => {
                  setInput(item.url);
                  void runParse(item.url);
                }}
              >
                <span className="badge">{item.platform}</span>
                <span className="history-title">{item.title}</span>
              </button>
            ))}
          </div>
        </section>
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
