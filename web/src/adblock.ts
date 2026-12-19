const SAME_ORIGIN_PROBES = ["/pagead/js/adsbygoogle.js", "/ads/adsbygoogle-check.js"];
const PROBE_MARKER = "__mkAdProbe";

// Un-surrogated AdSense/DoubleClick endpoints hard-blocked locally by uBlock Origin,
// uBO Lite, AdGuard, AdBlock Plus, and Brave Shields.
const EXTERNAL_AD_PROBES = [
  "https://googleads.g.doubleclick.net/pagead/id",
  "https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js"
];

// Local extension blocking (ERR_BLOCKED_BY_CLIENT / declarativeNetRequest) rejects in ~0.5-25ms
// before any packet leaves the device, whereas remote GFW resets / slow networks take much longer.
const LOCAL_BLOCK_MAX_MS = 80;

export interface AdBlockCheckResult {
  blocked: boolean;
  reason: "none" | "dom_bait" | "same_origin_bait" | "external_ad_blocked" | "test_override";
}

/**
 * Gate is controlled by VITE_ADBLOCK_GATE=1 (keep off during AdSense review).
 * Also supports ?test_adblock=1 (real detection) or ?test_adblock=force (force modal preview).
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

function waitTwoFrames(): Promise<void> {
  return new Promise((resolve) => {
    if (typeof requestAnimationFrame !== "function") {
      setTimeout(resolve, 32);
      return;
    }
    requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
  });
}

/**
 * Signal 1: Async 2-frame DOM cosmetic filter bait.
 * Waits 2 animation frames so uBlock Origin's cosmetic stylesheet/MutationObserver applies cleanly.
 */
async function checkDomBait(): Promise<boolean> {
  if (typeof document === "undefined" || !document.body) return false;
  const wrap = document.createElement("div");
  wrap.setAttribute("aria-hidden", "true");
  wrap.style.cssText =
    "position:fixed!important;left:-9999px!important;top:-9999px!important;pointer-events:none!important;";

  const ins = document.createElement("ins");
  ins.className = "adsbygoogle";
  ins.setAttribute("data-ad-client", "ca-pub-0000000000000000");
  ins.setAttribute("data-ad-slot", "0000000000");
  ins.style.cssText = "display:block;width:300px;height:250px;";
  ins.innerHTML = "&nbsp;";

  const banner = document.createElement("div");
  banner.id = "google_ads_iframe_0";
  banner.className = "ad-banner ad-unit pub_300x250";
  banner.style.cssText = "display:block;width:300px;height:250px;";
  banner.innerHTML = "&nbsp;";

  wrap.appendChild(ins);
  wrap.appendChild(banner);
  document.body.appendChild(wrap);

  try {
    await waitTwoFrames();
    for (const el of [ins, banner]) {
      const style = window.getComputedStyle(el);
      const rect = el.getBoundingClientRect();
      if (
        style.display === "none" ||
        style.visibility === "hidden" ||
        style.opacity === "0" ||
        rect.height < 10 ||
        rect.width < 10
      ) {
        return true;
      }
    }
    return false;
  } finally {
    wrap.remove();
  }
}

/**
 * Signal 2: Same-origin EasyList path probes (/pagead/js/adsbygoogle.js).
 * Served from our own Cloudflare edge so China mainland users have zero network false positives.
 */
async function checkSameOriginBaits(): Promise<boolean> {
  if (typeof window === "undefined" || typeof fetch !== "function") return false;
  for (const probePath of SAME_ORIGIN_PROBES) {
    const controller = new AbortController();
    const timer = window.setTimeout(() => controller.abort(), 2000);
    try {
      const resp = await fetch(`${probePath}?_=${Date.now()}`, {
        method: "GET",
        cache: "no-store",
        credentials: "omit",
        signal: controller.signal
      });
      if (!resp.ok) {
        if (resp.status === 403 || resp.status === 204) return true;
        continue;
      }
      const body = await resp.text();
      if (!body.includes(PROBE_MARKER)) return true;
    } catch (err) {
      if (err instanceof DOMException && err.name === "AbortError") {
        continue;
      }
      return true;
    } finally {
      window.clearTimeout(timer);
    }
  }
  return false;
}

/**
 * Signal 3: Timing-guarded AdSense/DoubleClick network probes.
 * uBlock Origin / uBO Lite / AdGuard / Brave hard-block googleads.g.doubleclick.net/pagead/id
 * locally inside the browser in < 80ms (ERR_BLOCKED_BY_CLIENT). Remote network/GFW timeouts
 * take far longer (or hit AbortError) and are ignored to prevent China false positives.
 */
async function checkExternalAdProbes(): Promise<boolean> {
  if (typeof window === "undefined" || typeof fetch !== "function") return false;
  for (const url of EXTERNAL_AD_PROBES) {
    const controller = new AbortController();
    const timer = window.setTimeout(() => controller.abort(), 1500);
    const started = performance.now();
    try {
      await fetch(`${url}?_=${Date.now()}`, {
        method: "GET",
        mode: "no-cors",
        cache: "no-store",
        credentials: "omit",
        signal: controller.signal
      });
    } catch (err) {
      const elapsed = performance.now() - started;
      if (err instanceof DOMException && err.name === "AbortError") {
        continue;
      }
      if (elapsed < LOCAL_BLOCK_MAX_MS) {
        return true;
      }
    } finally {
      window.clearTimeout(timer);
    }
  }
  return false;
}

export async function detectAdBlock(): Promise<AdBlockCheckResult> {
  if (typeof window === "undefined") {
    return { blocked: false, reason: "none" };
  }
  if (isForceTestMode()) {
    return { blocked: true, reason: "test_override" };
  }

  const [domBlocked, sameOriginBlocked, externalBlocked] = await Promise.all([
    checkDomBait(),
    checkSameOriginBaits(),
    checkExternalAdProbes()
  ]);

  if (domBlocked) return { blocked: true, reason: "dom_bait" };
  if (sameOriginBlocked) return { blocked: true, reason: "same_origin_bait" };
  if (externalBlocked) return { blocked: true, reason: "external_ad_blocked" };
  return { blocked: false, reason: "none" };
}
