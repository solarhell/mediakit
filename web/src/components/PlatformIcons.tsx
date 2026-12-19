export interface PlatformCatalogItem {
  id: string;
  hasLocalIcon: boolean;
}

/**
 * Full list of publicly displayed platforms (excluding YouTube for AdSense review compliance).
 * Original site icons are self-hosted in public/icons/platforms/<id>.png for instant,
 * reliable rendering with zero third-party network dependencies.
 */
export const DISPLAY_PLATFORMS: readonly PlatformCatalogItem[] = [
  { id: "bilibili", hasLocalIcon: true },
  { id: "douyin", hasLocalIcon: true },
  { id: "xiaohongshu", hasLocalIcon: true },
  { id: "kuaishou", hasLocalIcon: true },
  { id: "weibo", hasLocalIcon: true },
  { id: "wechat", hasLocalIcon: true },
  { id: "zhihu", hasLocalIcon: true },
  { id: "tiktok", hasLocalIcon: true },
  { id: "x", hasLocalIcon: true },
  { id: "instagram", hasLocalIcon: true },
  { id: "threads", hasLocalIcon: true },
  { id: "telegram", hasLocalIcon: true },
  { id: "reddit", hasLocalIcon: true },
  { id: "pinterest", hasLocalIcon: true },
  { id: "tumblr", hasLocalIcon: true },
  { id: "bluesky", hasLocalIcon: true },
  { id: "snapchat", hasLocalIcon: true },
  { id: "vimeo", hasLocalIcon: true },
  { id: "dailymotion", hasLocalIcon: true },
  { id: "twitch", hasLocalIcon: true },
  { id: "soundcloud", hasLocalIcon: true },
  { id: "niconico", hasLocalIcon: true },
  { id: "streamable", hasLocalIcon: true },
  { id: "imgur", hasLocalIcon: true },
  { id: "vk", hasLocalIcon: true },
  { id: "okru", hasLocalIcon: true },
  { id: "rumble", hasLocalIcon: true },
  { id: "odysee", hasLocalIcon: true },
  { id: "hls", hasLocalIcon: false },
  { id: "generic", hasLocalIcon: false }
] as const;

const LOCAL_ICON_IDS = new Set(
  DISPLAY_PLATFORMS.filter((item) => item.hasLocalIcon).map((item) => item.id)
);

export function PlatformIcon({ id, size = 20 }: { id: string; size?: number }) {
  if (LOCAL_ICON_IDS.has(id)) {
    return (
      <img
        className="platform-icon-img"
        src={`/icons/platforms/${id}.png`}
        alt=""
        width={size}
        height={size}
        loading="lazy"
        decoding="async"
        aria-hidden="true"
      />
    );
  }

  if (id === "hls") {
    return (
      <span
        className="platform-icon-fallback platform-icon-hls"
        style={{ width: size, height: size }}
        aria-hidden="true"
      >
        <svg viewBox="0 0 24 24" fill="none">
          <rect x="2" y="4.5" width="20" height="15" rx="3.5" stroke="currentColor" strokeWidth="1.8" />
          <path d="M10 9.2l5.2 2.8L10 14.8V9.2z" fill="currentColor" />
        </svg>
      </span>
    );
  }

  return (
    <span
      className="platform-icon-fallback"
      style={{ width: size, height: size }}
      aria-hidden="true"
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <circle cx="12" cy="12" r="8.5" />
        <path d="M3.5 12h17M12 3.5a12.5 12.5 0 0 1 0 17M12 3.5a12.5 12.5 0 0 0 0 17" />
      </svg>
    </span>
  );
}
