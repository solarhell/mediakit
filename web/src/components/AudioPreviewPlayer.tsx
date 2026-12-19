import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Audio, AudioPlayer, AudioSkin } from "@videojs/react/audio";
import "@videojs/react/audio/skin.css";
import type { Lang } from "../i18n";
import { PlayerI18nProvider, toPlayerLocale } from "./playerI18n";

type MediaPlayerState = "loading" | "buffering" | "playing" | "error";

export interface AudioPreviewPlayerProps {
  src: string;
  downloadHref: string;
  title?: string;
  lang: Lang;
}

export default function AudioPreviewPlayer({
  src,
  downloadHref,
  title,
  lang
}: AudioPreviewPlayerProps) {
  const { t } = useTranslation();
  const [mediaState, setMediaState] = useState<MediaPlayerState>("loading");
  const [retryNonce, setRetryNonce] = useState(0);

  useEffect(() => {
    setMediaState("loading");
  }, [src]);

  function handleRetry() {
    setMediaState("loading");
    setRetryNonce((n) => n + 1);
  }

  return (
    <div className="vjs-audio-shell">
      <PlayerI18nProvider locale={toPlayerLocale(lang)}>
        <AudioPlayer key={`${src}-${retryNonce}`} title={title || undefined}>
          <AudioSkin className="vjs-audio-skin">
            <Audio
              src={src}
              autoPlay
              preload="auto"
              onLoadStart={() => setMediaState("loading")}
              onWaiting={() => setMediaState("buffering")}
              onStalled={() => setMediaState("buffering")}
              onLoadedData={() => setMediaState("playing")}
              onCanPlay={() => setMediaState("playing")}
              onPlaying={() => setMediaState("playing")}
              onError={() => setMediaState("error")}
            />
          </AudioSkin>
        </AudioPlayer>
      </PlayerI18nProvider>

      {(mediaState === "loading" || mediaState === "buffering") && (
        <div className="audio-status" role="status">
          <span className="spinner sm" aria-hidden="true" />
          <span>
            {mediaState === "loading" ? t("common.playerLoading") : t("common.playerBuffering")}
          </span>
        </div>
      )}

      {mediaState === "error" && (
        <div className="audio-status error" role="alert">
          <span>{t("common.playerError")}</span>
          <button type="button" className="ghost-btn" onClick={handleRetry}>
            {t("common.playerRetry")}
          </button>
          <a className="ghost-btn link-btn" href={downloadHref} target="_blank" rel="noreferrer">
            {t("common.download")}
          </a>
        </div>
      )}
    </div>
  );
}
