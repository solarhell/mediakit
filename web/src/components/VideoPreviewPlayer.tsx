import { lazy, Suspense, type SyntheticEvent, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Video, VideoPlayer, VideoSkin } from "@videojs/react/video";
import "@videojs/react/video/skin.css";
import type { Lang } from "../i18n";
import { PlayerI18nProvider, toPlayerLocale } from "./playerI18n";

const HlsVideoElement = lazy(() => import("./HlsVideoElement"));

type MediaPlayerState = "idle" | "buffering" | "playing" | "error";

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
  const [mediaState, setMediaState] = useState<MediaPlayerState>("idle");
  const [videoAspect, setVideoAspect] = useState<{ w: number; h: number } | null>(null);
  const [retryNonce, setRetryNonce] = useState(0);

  useEffect(() => {
    setMediaState("idle");
    setVideoAspect(null);
  }, [src]);

  const useHls = isHlsStream(src, mimeType);
  const isPortrait = videoAspect !== null && videoAspect.w / videoAspect.h < 0.9;
  const skinStyle =
    videoAspect && !isPortrait
      ? { aspectRatio: `${videoAspect.w} / ${videoAspect.h}` }
      : undefined;

  const mediaProps = {
    src,
    poster: poster || undefined,
    autoPlay: false,
    playsInline: true,
    preload: "metadata" as const,
    ...(useHls ? { crossOrigin: "anonymous" as const } : {}),
    onLoadedMetadata: (e: SyntheticEvent<HTMLVideoElement>) => {
      const el = e.currentTarget;
      if (el.videoWidth > 0 && el.videoHeight > 0) {
        setVideoAspect({ w: el.videoWidth, h: el.videoHeight });
      }
    },
    onPlay: (e: SyntheticEvent<HTMLVideoElement>) => {
      if (e.currentTarget.readyState < 3) {
        setMediaState("buffering");
      }
    },
    onWaiting: () => setMediaState("buffering"),
    onStalled: () => setMediaState("buffering"),
    onPlaying: () => setMediaState("playing"),
    onCanPlay: () => setMediaState((prev) => (prev === "buffering" ? "playing" : prev)),
    onPause: () => setMediaState((prev) => (prev === "error" ? prev : "idle")),
    onError: () => setMediaState("error")
  };

  function handleRetry() {
    setMediaState("idle");
    setRetryNonce((n) => n + 1);
  }

  return (
    <div className="vjs-video-shell">
      <PlayerI18nProvider locale={toPlayerLocale(lang)}>
        <VideoPlayer key={`${src}-${retryNonce}`} title={title || undefined} poster={poster || undefined}>
          <VideoSkin
            className={isPortrait ? "vjs-video-skin is-portrait" : "vjs-video-skin"}
            style={skinStyle}
          >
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

      {mediaState === "buffering" && (
        <div className="player-overlay" role="status" aria-live="polite">
          <span className="spinner" aria-hidden="true" />
          <span>{t("common.playerBuffering")}</span>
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
