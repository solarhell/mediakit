export interface HistoryItem {
  /** Deduplication key (normalizedUrl or rawUrl). */
  id: string;
  /** Permanent server short_id for /item/{platform}/{shortId} links. */
  shortId?: string;
  /** Exact input URL preserved for reliable re-parsing (keeps xsec_token, ?p=N, etc.). */
  rawUrl: string;
  title: string;
  author: string;
  platform: string;
  durationSeconds: number;
  assetCount: number;
  isGallery: boolean;
  pinned: boolean;
  ts: number;
}

export const HISTORY_STORAGE_KEY = "mediakit_history_v1";

function normalizeLegacyItem(raw: unknown): HistoryItem | null {
  if (!raw || typeof raw !== "object") return null;
  const r = raw as Record<string, unknown>;
  const rawUrl =
    typeof r.rawUrl === "string" && r.rawUrl
      ? r.rawUrl
      : typeof r.url === "string" && r.url
        ? r.url
        : "";
  if (!rawUrl) return null;
  const id = typeof r.id === "string" && r.id ? r.id : rawUrl;
  return {
    id,
    shortId: typeof r.shortId === "string" && r.shortId ? r.shortId : undefined,
    rawUrl,
    title: typeof r.title === "string" && r.title ? r.title : rawUrl,
    author: typeof r.author === "string" ? r.author : "",
    platform: typeof r.platform === "string" ? r.platform : "generic",
    durationSeconds: typeof r.durationSeconds === "number" ? r.durationSeconds : 0,
    assetCount: typeof r.assetCount === "number" ? r.assetCount : 0,
    isGallery: Boolean(r.isGallery),
    pinned: Boolean(r.pinned),
    ts: typeof r.ts === "number" ? r.ts : Date.now()
  };
}

export function sortHistory(items: HistoryItem[]): HistoryItem[] {
  return [...items].sort((a, b) => {
    if (a.pinned !== b.pinned) return a.pinned ? -1 : 1;
    return b.ts - a.ts;
  });
}

export function loadHistory(): HistoryItem[] {
  if (typeof window === "undefined") return [];
  try {
    const raw = localStorage.getItem(HISTORY_STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    const seen = new Set<string>();
    const out: HistoryItem[] = [];
    for (const entry of parsed) {
      const item = normalizeLegacyItem(entry);
      if (item && !seen.has(item.id)) {
        seen.add(item.id);
        out.push(item);
      }
    }
    return sortHistory(out);
  } catch {
    return [];
  }
}

/**
 * Persists all user history items in browser localStorage with no artificial count cap.
 * Only trims the oldest unpinned entries if the browser actually throws QuotaExceededError.
 */
export function saveHistory(items: HistoryItem[]): HistoryItem[] {
  const sorted = sortHistory(items);
  if (typeof window === "undefined") return sorted;
  let candidate = sorted;
  while (true) {
    try {
      localStorage.setItem(HISTORY_STORAGE_KEY, JSON.stringify(candidate));
      return candidate;
    } catch {
      // Drop the oldest unpinned item if localStorage quota is truly full.
      let dropIdx = -1;
      for (let i = candidate.length - 1; i >= 0; i--) {
        if (!candidate[i].pinned) {
          dropIdx = i;
          break;
        }
      }
      if (dropIdx < 0) return candidate;
      candidate = [...candidate.slice(0, dropIdx), ...candidate.slice(dropIdx + 1)];
    }
  }
}

export function upsertHistory(
  current: HistoryItem[],
  entry: Omit<HistoryItem, "pinned" | "ts">
): HistoryItem[] {
  const existing = current.find((h) => h.id === entry.id || h.rawUrl === entry.rawUrl);
  const nextItem: HistoryItem = {
    ...entry,
    shortId: entry.shortId || existing?.shortId,
    pinned: existing?.pinned ?? false,
    ts: Date.now()
  };
  const rest = current.filter((h) => h.id !== entry.id && h.rawUrl !== entry.rawUrl);
  return saveHistory([nextItem, ...rest]);
}

export function exportHistoryJSON(items: HistoryItem[]): void {
  const blob = new Blob([JSON.stringify(items, null, 2)], { type: "application/json" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  const d = new Date();
  const stamp = `${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, "0")}${String(d.getDate()).padStart(2, "0")}`;
  a.href = url;
  a.download = `mediakit-history-${stamp}.json`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
