import { FormEvent, useEffect, useState } from "react";
import { mediaClient } from "./client";
import { MediaKind, type MediaAsset, type ParseResponse, type PlatformInfo } from "./gen/mediakit/v1/media_pb";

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
    headline: "全平台高清视频与图集下载",
    subtitle: "粘贴链接或分享文案，秒级解析原画视频、音频与高清图片，打开即用。",
    placeholder: "粘贴 B站、抖音、小红书、YouTube、TikTok、X 等链接或分享文案...",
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
    history: "最近解析",
    clearHistory: "清空历史",
    supported: "支持平台",
    duration: "时长",
    morePlatforms: "更多站点",
    features: [
      { title: "无水印原画", desc: "自动提取高清无水印视频、原声音乐与无损图集" },
      { title: "即贴即下", desc: "支持直接粘贴 App 分享口令，无需注册登录或安装插件" },
      { title: "多端通用", desc: "手机与电脑浏览器均可在线预览播放、一键保存" }
    ]
  },
  en: {
    eyebrow: "Free · No Login · Watermark-Free",
    headline: "Download HD Videos, Audio & Galleries",
    subtitle: "Paste any link or share text to save original-quality media in seconds.",
    placeholder: "Paste a link from Bilibili, Douyin, Xiaohongshu, YouTube, TikTok, X...",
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
    history: "Recent",
    clearHistory: "Clear",
    supported: "Supported Platforms",
    duration: "Duration",
    morePlatforms: "More Sites",
    features: [
      { title: "Original Quality", desc: "Save watermark-free HD videos, audio tracks, and full galleries" },
      { title: "Paste & Go", desc: "Works with raw URLs or share copy — no account or extension required" },
      { title: "Every Device", desc: "Preview and download smoothly on desktop and mobile browsers" }
    ]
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

export function App() {
  const [lang, setLang] = useState<Lang>("zh");
  const [input, setInput] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<ParseResponse | null>(null);
  const [platforms, setPlatforms] = useState<PlatformInfo[]>([]);
  const [history, setHistory] = useState<HistoryItem[]>(() => loadHistory());
  const [showPreview, setShowPreview] = useState(false);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const t = I18N[lang];

  useEffect(() => {
    mediaClient
      .listPlatforms({})
      .then((res) => setPlatforms(res.platforms))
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
      setError(err instanceof Error ? err.message : String(err));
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
        <div className="brand">
          <span className="brand-dot" />
          <strong>MediaKit</strong>
        </div>
        <button
          type="button"
          className="lang-btn"
          onClick={() => setLang((l) => (l === "zh" ? "en" : "zh"))}
        >
          {lang === "zh" ? "EN" : "中文"}
        </button>
      </nav>

      <header className="hero">
        <span className="eyebrow">{t.eyebrow}</span>
        <h1>{t.headline}</h1>
        <p>{t.subtitle}</p>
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
                      <a className="btn-dl" href={href} target="_blank" rel="noreferrer">
                        {t.download}
                      </a>
                      <button
                        type="button"
                        className="btn-copy"
                        onClick={() => void onCopy(asset.id, href)}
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
        <section className="features">
          {t.features.map((f) => (
            <div key={f.title} className="feature-card">
              <h3>{f.title}</h3>
              <p>{f.desc}</p>
            </div>
          ))}
        </section>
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
    </main>
  );
}
