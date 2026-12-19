const PROBE_URL = "/ads/adsbygoogle-check.js";
const PROBE_MARKER = "__mkAdProbe";

export interface AdBlockCheckResult {
  blocked: boolean;
  reason: "none" | "dom_bait" | "network_bait" | "test_override";
}

/**
 * Gate is controlled by VITE_ADBLOCK_GATE=1 (keep off during AdSense review).
 * Also supports ?test_adblock=1 in URL so site owners can preview the gate anytime.
 */
export function isAdblockGateEnabled(): boolean {
  if (typeof window !== "undefined") {
    const params = new URLSearchParams(window.location.search);
    const testParam = params.get("test_adblock");
    if (testParam === "1" || testParam === "force") return true;
  }
  const flag = String(import.meta.env.VITE_ADBLOCK_GATE || "").trim().toLowerCase();
  return flag === "1" || flag === "true";
}

function isForceTestMode(): boolean {
  if (typeof window === "undefined") return false;
  const params = new URLSearchParams(window.location.search);
  return params.get("test_adblock") === "force";
}

/**
 * Signal 1: Pure local DOM cosmetic filter bait (zero network dependency, 0% China false positives).
 * Catches uBlock Origin, AdBlock Plus, AdGuard, Brave Shields, and Safari content blockers.
 */
function checkDomBait(): boolean {
  if (typeof document === "undefined" || !document.body) return false;
  const bait = document.createElement("div");
  bait.className = "adsbox ad-banner ad-unit pub_300x250 pub_300x250m text-ad";
  bait.setAttribute("aria-hidden", "true");
  bait.style.cssText =
    "position:fixed!important;left:-9999px!important;top:-9999px!important;width:1px!important;height:1px!important;pointer-events:none!important;";
  bait.innerHTML = "&nbsp;";
  document.body.appendChild(bait);
  try {
    const style = window.getComputedStyle(bait);
    if (
      bait.offsetParent === null &&
      style.position !== "fixed"
    ) {
      return true;
    }
    if (
      bait.offsetHeight === 0 ||
      bait.offsetWidth === 0 ||
      style.display === "none" ||
      style.visibility === "hidden" ||
      style.opacity === "0"
    ) {
      return true;
    }
    return false;
  } finally {
    bait.remove();
  }
}

/**
 * Signal 2: Same-origin network bait (/ads/adsbygoogle-check.js).
 * Served from our own Cloudflare edge so mainland China users never suffer GFW false positives;
 * only network-level ad blockers (uBlock, AdGuard, Brave, DNS sinkholes) block or empty-stub it.
 */
async function checkSameOriginNetworkBait(): Promise<boolean> {
  if (typeof window === "undefined" || typeof fetch !== "function") return false;
  const controller = new AbortController();
  const timer = window.setTimeout(() => controller.abort(), 2500);
  try {
    const resp = await fetch(`${PROBE_URL}?_=${Date.now()}`, {
      method: "GET",
      cache: "no-store",
      credentials: "omit",
      signal: controller.signal
    });
    if (!resp.ok) {
      // Ad blockers sometimes return synthetic 403/404 or empty 200 stubs; only flag 403/404/204/empty.
      return resp.status === 403 || resp.status === 204;
    }
    const body = await resp.text();
    // Surrogate/noop replacement scripts from uBlock/AdGuard omit our marker.
    return !body.includes(PROBE_MARKER);
  } catch (err) {
    // Ignore timeouts/aborts so slow mobile connections are never falsely blocked.
    if (err instanceof DOMException && err.name === "AbortError") {
      return false;
    }
    // ERR_BLOCKED_BY_CLIENT surfaces as TypeError in Chromium/Firefox/Safari.
    return true;
  } finally {
    window.clearTimeout(timer);
  }
}

export async function detectAdBlock(): Promise<AdBlockCheckResult> {
  if (typeof window === "undefined") {
    return { blocked: false, reason: "none" };
  }
  if (isForceTestMode()) {
    return { blocked: true, reason: "test_override" };
  }
  if (checkDomBait()) {
    return { blocked: true, reason: "dom_bait" };
  }
  if (await checkSameOriginNetworkBait()) {
    return { blocked: true, reason: "network_bait" };
  }
  return { blocked: false, reason: "none" };
}
