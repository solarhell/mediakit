import { lazy, Suspense, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Video, VideoPlayer, VideoSkin } from "@videojs/react/video";
import "@videojs/react/video/skin.css";
import type { Lang } from "../i18n";
import { PlayerI18nProvider, toPlayerLocale } from "./playerI18n";

const HlsVideoElement = lazy(() => import("./HlsVideoElement"));

type MediaPlayerState = "loading" | "buffering" | "playing" | "error";

export interface VideoPreviewPlayerProps {
  src: string;
  downloadHref: string;
  mimeType: string;
  title?: string;
  poster?: string;
  lang: Lang;
}

function isHlsStream(src: string, mimeType: string): boolean {
  const lowerMime = mimeType.toLowerCase();
  if (lowerMime.includes("mpegurl") || lowerMime.includes("m3u8")) return true;
  return src.includes("/hls?") || /\.m3u8(\?|$)/i.test(src);
}

export default function VideoPreviewPlayer({
  src,
  downloadHref,
  mimeType,
  title,
  poster,
  lang
}: VideoPreviewPlayerProps) {
  const { t } = useTranslation();
  const [mediaState, setMediaState] = useState<MediaPlayerState>("loading");
  const [retryNonce, setRetryNonce] = useState(0);

  useEffect(() => {
    setMediaState("loading");
  }, [src]);

  const useHls = isHlsStream(src, mimeType);
  const mediaProps = {
    src,
    poster: poster || undefined,
    autoPlay: true,
    playsInline: true,
    preload: "auto" as const,
    ...(useHls ? { crossOrigin: "anonymous" as const } : {}),
    onLoadStart: () => setMediaState("loading"),
    onWaiting: () => setMediaState("buffering"),
    onStalled: () => setMediaState("buffering"),
    onLoadedData: () => setMediaState("playing"),
    onCanPlay: () => setMediaState("playing"),
    onPlaying: () => setMediaState("playing"),
    onError: () => setMediaState("error")
  };

  function handleRetry() {
    setMediaState("loading");
    setRetryNonce((n) => n + 1);
  }

  return (
    <div className="vjs-video-shell">
      <PlayerI18nProvider locale={toPlayerLocale(lang)}>
        <VideoPlayer key={`${src}-${retryNonce}`} title={title || undefined} poster={poster || undefined}>
          <VideoSkin className="vjs-video-skin">
            {useHls ? (
              <Suspense fallback={null}>
                <HlsVideoElement {...mediaProps} />
              </Suspense>
            ) : (
              <Video {...mediaProps} />
            )}
          </VideoSkin>
        </VideoPlayer>
      </PlayerI18nProvider>

      {(mediaState === "loading" || mediaState === "buffering") && (
        <div className="player-overlay" role="status" aria-live="polite">
          <span className="spinner" aria-hidden="true" />
          <span>
            {mediaState === "loading" ? t("common.playerLoading") : t("common.playerBuffering")}
          </span>
        </div>
      )}

      {mediaState === "error" && (
        <div className="player-error" role="alert">
          <p>{t("common.playerError")}</p>
          <div className="player-error-actions">
            <button type="button" className="ghost-btn" onClick={handleRetry}>
              {t("common.playerRetry")}
            </button>
            <a className="ghost-btn link-btn" href={src} target="_blank" rel="noreferrer">
              {t("common.openDirect")}
            </a>
            <a className="btn-dl" href={downloadHref} target="_blank" rel="noreferrer">
              {t("common.download")}
            </a>
          </div>
        </div>
      )}
    </div>
  );
}
