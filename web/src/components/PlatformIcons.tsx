import type { ReactNode } from "react";

export interface PlatformCatalogItem {
  id: string;
  accent: string;
  bg: string;
  border: string;
}

/**
 * Full list of publicly displayed platforms (excluding YouTube for AdSense review compliance).
 * Order prioritizes the most widely used platforms first, followed by global video/social/audio sites.
 */
export const DISPLAY_PLATFORMS: readonly PlatformCatalogItem[] = [
  { id: "bilibili", accent: "#00aeec", bg: "rgba(0, 174, 236, 0.14)", border: "rgba(0, 174, 236, 0.32)" },
  { id: "douyin", accent: "#fe2c55", bg: "rgba(254, 44, 85, 0.14)", border: "rgba(254, 44, 85, 0.32)" },
  { id: "xiaohongshu", accent: "#ff2442", bg: "rgba(255, 36, 66, 0.14)", border: "rgba(255, 36, 66, 0.32)" },
  { id: "kuaishou", accent: "#ff5000", bg: "rgba(255, 80, 0, 0.14)", border: "rgba(255, 80, 0, 0.32)" },
  { id: "weibo", accent: "#e6162d", bg: "rgba(230, 22, 45, 0.14)", border: "rgba(230, 22, 45, 0.32)" },
  { id: "wechat", accent: "#07c160", bg: "rgba(7, 193, 96, 0.14)", border: "rgba(7, 193, 96, 0.32)" },
  { id: "zhihu", accent: "#1772f6", bg: "rgba(23, 114, 246, 0.14)", border: "rgba(23, 114, 246, 0.32)" },
  { id: "tiktok", accent: "#25f4ee", bg: "rgba(37, 244, 238, 0.12)", border: "rgba(37, 244, 238, 0.28)" },
  { id: "x", accent: "#e6edf3", bg: "rgba(230, 237, 243, 0.10)", border: "rgba(230, 237, 243, 0.24)" },
  { id: "instagram", accent: "#e1306c", bg: "rgba(225, 48, 108, 0.14)", border: "rgba(225, 48, 108, 0.32)" },
  { id: "threads", accent: "#e6edf3", bg: "rgba(230, 237, 243, 0.10)", border: "rgba(230, 237, 243, 0.24)" },
  { id: "telegram", accent: "#26a5e4", bg: "rgba(38, 165, 228, 0.14)", border: "rgba(38, 165, 228, 0.32)" },
  { id: "reddit", accent: "#ff4500", bg: "rgba(255, 69, 0, 0.14)", border: "rgba(255, 69, 0, 0.32)" },
  { id: "pinterest", accent: "#e60023", bg: "rgba(230, 0, 35, 0.14)", border: "rgba(230, 0, 35, 0.32)" },
  { id: "tumblr", accent: "#6da9e4", bg: "rgba(109, 169, 228, 0.14)", border: "rgba(109, 169, 228, 0.32)" },
  { id: "bluesky", accent: "#1185fe", bg: "rgba(17, 133, 254, 0.14)", border: "rgba(17, 133, 254, 0.32)" },
  { id: "snapchat", accent: "#fffc00", bg: "rgba(255, 252, 0, 0.12)", border: "rgba(255, 252, 0, 0.30)" },
  { id: "vimeo", accent: "#1ab7ea", bg: "rgba(26, 183, 234, 0.14)", border: "rgba(26, 183, 234, 0.32)" },
  { id: "dailymotion", accent: "#00d2f3", bg: "rgba(0, 210, 243, 0.14)", border: "rgba(0, 210, 243, 0.32)" },
  { id: "twitch", accent: "#9146ff", bg: "rgba(145, 70, 255, 0.14)", border: "rgba(145, 70, 255, 0.32)" },
  { id: "soundcloud", accent: "#ff5500", bg: "rgba(255, 85, 0, 0.14)", border: "rgba(255, 85, 0, 0.32)" },
  { id: "niconico", accent: "#d0d7de", bg: "rgba(208, 215, 222, 0.10)", border: "rgba(208, 215, 222, 0.24)" },
  { id: "streamable", accent: "#0f90fa", bg: "rgba(15, 144, 250, 0.14)", border: "rgba(15, 144, 250, 0.32)" },
  { id: "imgur", accent: "#1bb76e", bg: "rgba(27, 183, 110, 0.14)", border: "rgba(27, 183, 110, 0.32)" },
  { id: "vk", accent: "#0077ff", bg: "rgba(0, 119, 255, 0.14)", border: "rgba(0, 119, 255, 0.32)" },
  { id: "okru", accent: "#ee8208", bg: "rgba(238, 130, 8, 0.14)", border: "rgba(238, 130, 8, 0.32)" },
  { id: "rumble", accent: "#85c742", bg: "rgba(133, 199, 66, 0.14)", border: "rgba(133, 199, 66, 0.32)" },
  { id: "odysee", accent: "#ef1970", bg: "rgba(239, 25, 112, 0.14)", border: "rgba(239, 25, 112, 0.32)" },
  { id: "hls", accent: "#58a6ff", bg: "rgba(88, 166, 255, 0.14)", border: "rgba(88, 166, 255, 0.32)" },
  { id: "generic", accent: "#8b949e", bg: "rgba(139, 148, 158, 0.12)", border: "rgba(139, 148, 158, 0.28)" }
] as const;

const CATALOG_MAP = new Map(DISPLAY_PLATFORMS.map((item) => [item.id, item]));

function renderGlyph(id: string): ReactNode {
  switch (id) {
    case "bilibili":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <path d="M8 4l2.5 3M16 4l-2.5 3" />
          <rect x="3.5" y="7" width="17" height="12.5" rx="3.2" />
          <path d="M8.5 11.8v2.2M15.5 11.8v2.2" strokeWidth="2.2" />
        </svg>
      );
    case "douyin":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <path
            d="M15.2 4.2c.6 1.9 2.1 3.3 4 3.6v2.7c-1.5-.1-2.9-.6-4-1.5v5.6a5.1 5.1 0 1 1-4.4-5v2.8a2.3 2.3 0 1 0 1.6 2.2V4.2h2.8z"
            fill="#25f4ee"
            transform="translate(-0.7 -0.5)"
          />
          <path
            d="M15.2 4.2c.6 1.9 2.1 3.3 4 3.6v2.7c-1.5-.1-2.9-.6-4-1.5v5.6a5.1 5.1 0 1 1-4.4-5v2.8a2.3 2.3 0 1 0 1.6 2.2V4.2h2.8z"
            fill="#fe2c55"
            transform="translate(0.7 0.5)"
          />
          <path
            d="M15.2 4.2c.6 1.9 2.1 3.3 4 3.6v2.7c-1.5-.1-2.9-.6-4-1.5v5.6a5.1 5.1 0 1 1-4.4-5v2.8a2.3 2.3 0 1 0 1.6 2.2V4.2h2.8z"
            fill="#ffffff"
          />
        </svg>
      );
    case "tiktok":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <path
            d="M14.8 4.2c.7 2 2.2 3.4 4.2 3.7v2.7c-1.6-.1-3-.6-4.2-1.5v5.5a5 5 0 1 1-4.3-4.9v2.7a2.3 2.3 0 1 0 1.6 2.2V4.2h2.7z"
            fill="#fe2c55"
            transform="translate(0.8 0.5)"
          />
          <path
            d="M14.8 4.2c.7 2 2.2 3.4 4.2 3.7v2.7c-1.6-.1-3-.6-4.2-1.5v5.5a5 5 0 1 1-4.3-4.9v2.7a2.3 2.3 0 1 0 1.6 2.2V4.2h2.7z"
            fill="#25f4ee"
            transform="translate(-0.7 -0.4)"
          />
          <path
            d="M14.8 4.2c.7 2 2.2 3.4 4.2 3.7v2.7c-1.6-.1-3-.6-4.2-1.5v5.5a5 5 0 1 1-4.3-4.9v2.7a2.3 2.3 0 1 0 1.6 2.2V4.2h2.7z"
            fill="#f0f6fc"
          />
        </svg>
      );
    case "xiaohongshu":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <rect x="3" y="4" width="18" height="16" rx="4" fill="currentColor" />
          <path d="M6.8 9.2h10.4M6.8 12.2h7.6M6.8 15.2h9.2" stroke="#ffffff" strokeWidth="1.9" strokeLinecap="round" />
        </svg>
      );
    case "kuaishou":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <circle cx="8.2" cy="8.2" r="3" stroke="currentColor" strokeWidth="2" />
          <circle cx="15.2" cy="8.2" r="3" stroke="currentColor" strokeWidth="2" />
          <rect x="4.5" y="11.2" width="12.5" height="8" rx="2.4" fill="currentColor" />
          <path d="M17 13.4l3.5-1.9v7.4L17 17v-3.6z" fill="currentColor" />
        </svg>
      );
    case "weibo":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <path
            d="M10.4 18.8c-4.2 0-7.2-2-7.2-4.8 0-2.5 2.4-5.4 5.7-6.6 1.7-.6 2.8-.2 2.4.9-.2.5.1.7.7.5 1.7-.6 3.5-.4 4.1.6.4.6.2 1.4-.4 2.1-.3.3-.2.6.2.7 1.3.4 2.1 1.3 2.1 2.4 0 2.5-3.4 4.2-7.6 4.2z"
            fill="currentColor"
          />
          <circle cx="10.2" cy="14.6" r="1.7" fill="#0d1117" />
          <path d="M16.2 5.4a5.2 5.2 0 0 1 4.4 4.4M15.8 8.1a2.7 2.7 0 0 1 2.2 2.2" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" />
        </svg>
      );
    case "wechat":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <path
            d="M9.6 5.2c-3.7 0-6.6 2.4-6.6 5.4 0 1.7.9 3.2 2.4 4.2l-.6 2.1 2.2-1.1c.8.2 1.7.4 2.6.4 3.7 0 6.6-2.4 6.6-5.4S13.3 5.2 9.6 5.2z"
            fill="currentColor"
          />
          <circle cx="7.4" cy="9.6" r="0.9" fill="#0d1117" />
          <circle cx="11.6" cy="9.6" r="0.9" fill="#0d1117" />
          <path
            d="M16.2 10.8c2.7 0 4.8 1.8 4.8 4 0 1.2-.7 2.3-1.7 3l.4 1.6-1.7-.8c-.6.2-1.2.3-1.8.3-2.7 0-4.8-1.8-4.8-4s2.1-4.1 4.8-4.1z"
            fill="currentColor"
            opacity="0.86"
          />
          <circle cx="14.6" cy="14.2" r="0.75" fill="#0d1117" />
          <circle cx="17.8" cy="14.2" r="0.75" fill="#0d1117" />
        </svg>
      );
    case "zhihu":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <text x="12" y="16.5" textAnchor="middle" fill="currentColor" fontSize="13.5" fontWeight="800" fontFamily="system-ui, sans-serif">
            知
          </text>
        </svg>
      );
    case "x":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor">
          <path d="M17.5 4.2h2.9l-6.4 7.3 7.5 8.3h-5.9l-4.6-5.6-4.9 5.6H3.2l6.8-7.8-7.2-7.8h6l4.2 5.1 4.5-5.1zm-1 14h1.6L7.7 5.8H6l10.5 12.4z" />
        </svg>
      );
    case "instagram":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9">
          <rect x="4" y="4" width="16" height="16" rx="4.6" />
          <circle cx="12" cy="12" r="3.7" />
          <circle cx="16.7" cy="7.4" r="1.1" fill="currentColor" stroke="none" />
        </svg>
      );
    case "threads":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
          <path d="M17.8 11.8c0 4.1-2.5 7-6.3 7-3.6 0-6.2-2.7-6.2-6.8S8 5.2 12 5.2c3.2 0 5.5 1.7 6.1 4.4" />
          <path d="M14.7 12c0 1.8-1.2 3-2.9 3-1.4 0-2.4-.9-2.4-2.1 0-1.3 1.1-2.2 2.8-2.2 1 0 1.8.2 2.5.6v1.5c0 1.3.7 2.1 1.7 2.1" />
        </svg>
      );
    case "telegram":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor">
          <path d="M20.3 4.8L3.7 11.2c-1.1.4-1.1 1.1-.2 1.4l4.2 1.3 1.6 5.1c.2.5.1.7.7.7.5 0 .7-.2 1-.5l2.1-2 4.3 3.2c.8.4 1.3.2 1.5-.7l2.8-13.2c.3-1.2-.4-1.8-1.4-1.7zM9.4 13.7l8.2-5.1c.4-.2.7-.1.4.2l-6.7 6-.3 2.8-1.6-3.9z" />
        </svg>
      );
    case "reddit":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <circle cx="12" cy="13.5" r="6.2" fill="currentColor" />
          <circle cx="5.6" cy="12.2" r="1.6" fill="currentColor" />
          <circle cx="18.4" cy="12.2" r="1.6" fill="currentColor" />
          <path d="M12 7.3l1.3-3.5 3.2.8" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
          <circle cx="17.5" cy="4.8" r="1.2" fill="currentColor" />
          <circle cx="9.8" cy="12.8" r="1.1" fill="#0d1117" />
          <circle cx="14.2" cy="12.8" r="1.1" fill="#0d1117" />
          <path d="M9.6 15.8c1.3 1 3.5 1 4.8 0" stroke="#0d1117" strokeWidth="1.4" strokeLinecap="round" />
        </svg>
      );
    case "pinterest":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor">
          <path d="M12.2 3.8c-4.7 0-7.7 3.1-7.7 6.8 0 1.9.9 3.6 2.4 4.2.3.1.4 0 .5-.3l.4-1.5c0-.2 0-.3-.1-.5-.5-.6-.8-1.4-.8-2.3 0-2.5 2-4.6 5.1-4.6 2.8 0 4.5 1.7 4.5 4.2 0 2.9-1.4 5.1-3.3 5.1-1.1 0-1.9-.9-1.6-2 .3-1.3.9-2.7.9-3.6 0-.8-.4-1.5-1.4-1.5-1.1 0-2 1.1-2 2.7 0 1 .3 1.7.3 1.7l-1.4 5.9c-.4 1.6-.1 3.7 0 3.9.1.1.2.2.3.1.1-.1 1.6-2 2.1-3.7l.7-2.6c.4.8 1.5 1.4 2.7 1.4 3.5 0 6-3.1 6-7.2 0-3.5-3-6.2-7.6-6.2z" />
        </svg>
      );
    case "tumblr":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor">
          <path d="M14.6 19.6c-3 0-4.9-1.6-4.9-4.9v-5H7.5V7c2-.7 3.2-2.4 3.4-4.2h2.5v4h3.2v2.9h-3.2v4.6c0 1.4.7 2.1 2 2.1.6 0 1.2-.2 1.7-.4v2.8c-.7.5-1.6.8-2.5.8z" />
        </svg>
      );
    case "bluesky":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor">
          <path d="M12 10.9c-1.4-2.8-5.1-6.5-7.4-7.6C3 2.5 2.5 3.7 2.5 5c0 1.2.7 5.7 1.2 6.6.9 1.6 2.5 2.1 4.1 1.9-2.8.4-5.1 1.8-2.1 5.6 2.7 3.3 5.1-.5 6.3-2.9 1.2 2.4 3.6 6.2 6.3 2.9 3-3.8.7-5.2-2.1-5.6 1.6.2 3.2-.3 4.1-1.9.5-.9 1.2-5.4 1.2-6.6 0-1.3-.5-2.5-2.1-1.7-2.3 1.1-6 4.8-7.4 7.6z" />
        </svg>
      );
    case "snapchat":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinejoin="round">
          <path d="M12 4.2c-3 0-5 2.1-5 5.2v2.1c-.9.2-1.8.6-1.8 1.2 0 .7 1 .9 1.7 1.1-.4 1.5-1.4 2.8-2.9 3.4 1.1.6 2.4.8 3.6 1 .4.9 1.3 1.5 2.5 1.5.7 0 1.3-.3 1.9-.3s1.2.3 1.9.3c1.2 0 2.1-.6 2.5-1.5 1.2-.2 2.5-.4 3.6-1-1.5-.6-2.5-1.9-2.9-3.4.7-.2 1.7-.4 1.7-1.1 0-.6-.9-1-1.8-1.2V9.4c0-3.1-2-5.2-5-5.2z" />
        </svg>
      );
    case "vimeo":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor">
          <path d="M20.4 7.8c-.1 1.7-1.3 4.1-3.6 7-2.4 3.1-4.5 4.7-6.2 4.7-1.1 0-2-1-2.7-3l-1.5-5.4c-.5-2-1.1-3-1.8-3-.1 0-.6.3-1.5.9L2.2 7.8c1-.9 2-1.8 2.9-2.6 1.3-1.1 2.3-1.7 3-1.8 1.6-.2 2.6.9 2.9 3.3.4 2.6.7 4.2.9 4.8.5 2.1 1 3.2 1.6 3.2.4 0 1.1-.7 2-2.1.9-1.4 1.4-2.4 1.4-3.1.1-1.2-.3-1.8-1.4-1.8-.5 0-1 .1-1.6.4 1.1-3.5 3.1-5.2 6-5.1 2.2.1 3.2 1.5 3.1 4.2z" />
        </svg>
      );
    case "dailymotion":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor">
          <path d="M14.3 4.2v5.4a4.7 4.7 0 0 0-3.3-1.3c-3 0-5.4 2.5-5.4 5.7s2.4 5.7 5.4 5.7c1.4 0 2.6-.6 3.5-1.6v1.3h3.2V4.2h-3.4zm-2.7 12.6c-1.5 0-2.7-1.2-2.7-2.8s1.2-2.8 2.7-2.8 2.7 1.2 2.7 2.8-1.2 2.8-2.7 2.8z" />
        </svg>
      );
    case "twitch":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <path d="M5.2 4h14.6v10.2l-3.8 3.8h-3.4l-2.6 2.6v-2.6H5.2V4z" stroke="currentColor" strokeWidth="1.9" strokeLinejoin="round" />
          <path d="M11 8.4v4M15.4 8.4v4" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
        </svg>
      );
    case "soundcloud":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <path d="M12.2 16.8h6.2a2.8 2.8 0 0 0 .3-5.6 4.4 4.4 0 0 0-7.7-2.4v8h1.2z" fill="currentColor" />
          <path d="M3.5 13.5v3.3M5.8 11.4v5.4M8.1 10.2v6.6" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" />
        </svg>
      );
    case "niconico":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
          <path d="M8.5 4.2L12 7.5l3.5-3.3" />
          <rect x="3.8" y="7.5" width="16.4" height="11.2" rx="2.4" />
          <path d="M7.8 18.7l-1 1.6M16.2 18.7l1 1.6" />
          <circle cx="9.2" cy="13" r="1" fill="currentColor" stroke="none" />
          <circle cx="14.8" cy="13" r="1" fill="currentColor" stroke="none" />
        </svg>
      );
    case "streamable":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor">
          <path d="M7.2 5.2l11.6 6.8-11.6 6.8V5.2z" />
        </svg>
      );
    case "imgur":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor">
          <circle cx="12" cy="6.6" r="2.2" />
          <rect x="9.9" y="10.4" width="4.2" height="9.4" rx="2.1" />
        </svg>
      );
    case "vk":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <text x="12" y="15.8" textAnchor="middle" fill="currentColor" fontSize="11.5" fontWeight="800" fontFamily="system-ui, sans-serif">
            VK
          </text>
        </svg>
      );
    case "okru":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
          <circle cx="12" cy="7.6" r="2.8" />
          <path d="M7.8 13.4c2.4 1.6 6 1.6 8.4 0M12 14.8l-3.4 4.2M12 14.8l3.4 4.2" />
        </svg>
      );
    case "rumble":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor">
          <path d="M8.6 5.6c2.6.8 6.4 3 8.8 5.2 1 .9 1 2.3 0 3.2-2.4 2.2-6.2 4.4-8.8 5.2-1.5.5-2.8-.6-2.8-2.1V7.7c0-1.5 1.3-2.6 2.8-2.1z" />
        </svg>
      );
    case "odysee":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
          <circle cx="12" cy="12" r="7.5" />
          <path d="M9.5 15c.2-3 2-5.5 5-6-1 2.2-.8 4.4 0 6" />
        </svg>
      );
    case "hls":
      return (
        <svg viewBox="0 0 24 24" fill="none">
          <rect x="2.8" y="5.5" width="18.4" height="13" rx="3" stroke="currentColor" strokeWidth="1.7" />
          <text x="12" y="14.4" textAnchor="middle" fill="currentColor" fontSize="7.4" fontWeight="800" fontFamily="ui-monospace, monospace">
            HLS
          </text>
        </svg>
      );
    default:
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
          <circle cx="12" cy="12" r="8.2" />
          <path d="M3.8 12h16.4M12 3.8a12.4 12.4 0 0 1 0 16.4M12 3.8a12.4 12.4 0 0 0 0 16.4" />
        </svg>
      );
  }
}

export function PlatformIcon({ id, size = 20 }: { id: string; size?: number }) {
  const meta = CATALOG_MAP.get(id) ?? CATALOG_MAP.get("generic")!;
  return (
    <span
      className="platform-icon"
      style={{
        width: size,
        height: size,
        color: meta.accent,
        backgroundColor: meta.bg,
        borderColor: meta.border
      }}
      aria-hidden="true"
    >
      {renderGlyph(id)}
    </span>
  );
}
