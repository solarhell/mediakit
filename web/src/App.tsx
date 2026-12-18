import { FormEvent, useState } from "react";
import { mediaClient } from "./client";
import type { ParseResponse } from "./gen/mediakit/v1/media_pb";

function formatSize(bytes: bigint): string {
  const n = Number(bytes);
  if (!n || n <= 0) return "";
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

export function App() {
  const [input, setInput] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<ParseResponse | null>(null);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (!input.trim()) return;
    setLoading(true);
    setError(null);
    try {
      const resp = await mediaClient.parse({ rawInput: input.trim() });
      setResult(resp);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setResult(null);
    } finally {
      setLoading(false);
    }
  }

  return (
    <main className="container">
      <header className="hero">
        <h1>MediaKit</h1>
        <p>粘贴 Bilibili、抖音、小红书、YouTube、TikTok、X 等链接或分享文案，一键解析下载。</p>
      </header>

      <form className="search-form" onSubmit={onSubmit}>
        <input
          type="text"
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder="粘贴媒体链接或包含链接的分享文案..."
          disabled={loading}
        />
        <button type="submit" disabled={loading || !input.trim()}>
          {loading ? "解析中..." : "解析"}
        </button>
      </form>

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
                {result.resolvedBy && <span className="badge muted">{result.resolvedBy}</span>}
              </div>
              <h2>{result.title}</h2>
              {result.author && <p className="author">{result.author}</p>}
            </div>
          </div>

          <div className="assets">
            {result.assets.map((asset) => {
              const href = asset.preferProxy && asset.proxyUrl
                ? asset.proxyUrl
                : asset.directUrl || asset.proxyUrl;
              return (
                <a
                  key={asset.id}
                  className="asset-btn"
                  href={href}
                  target="_blank"
                  rel="noreferrer"
                >
                  <span>{asset.label || asset.extension.toUpperCase()}</span>
                  <small>
                    {asset.extension.toUpperCase()}
                    {formatSize(asset.sizeBytes) ? ` · ${formatSize(asset.sizeBytes)}` : ""}
                  </small>
                </a>
              );
            })}
          </div>
        </section>
      )}
    </main>
  );
}
