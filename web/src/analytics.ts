declare global {
  interface Window {
    dataLayer?: unknown[];
    gtag?: (...args: unknown[]) => void;
    adsbygoogle?: unknown[];
  }
}

let initialized = false;
let gaMeasurementId = "";
let lastTrackedPath = "";

/**
 * Initializes Google Analytics 4 (VITE_GA_MEASUREMENT_ID) and optional
 * Cloudflare Web Analytics (VITE_CF_BEACON_TOKEN). No-op when unset.
 */
export function initAnalytics(): void {
  if (typeof window === "undefined" || initialized) return;
  initialized = true;

  const gaId = (import.meta.env.VITE_GA_MEASUREMENT_ID || "").trim();
  if (gaId) {
    gaMeasurementId = gaId;
    window.dataLayer = window.dataLayer || [];
    window.gtag = function gtag(...args: unknown[]) {
      window.dataLayer?.push(args);
    };
    window.gtag("js", new Date());
    // Disable automatic initial page_view so trackPageView() owns SPA route transitions cleanly.
    window.gtag("config", gaId, {
      anonymize_ip: true,
      send_page_view: false
    });

    const script = document.createElement("script");
    script.async = true;
    script.src = `https://www.googletagmanager.com/gtag/js?id=${encodeURIComponent(gaId)}`;
    document.head.appendChild(script);
  }

  const cfToken = (import.meta.env.VITE_CF_BEACON_TOKEN || "").trim();
  if (cfToken) {
    const cfScript = document.createElement("script");
    cfScript.defer = true;
    cfScript.src = "https://static.cloudflareinsights.com/beacon.min.js";
    cfScript.setAttribute("data-cf-beacon", JSON.stringify({ token: cfToken }));
    document.head.appendChild(cfScript);
  }
}

export function trackPageView(path: string, title?: string): void {
  if (typeof window === "undefined" || !gaMeasurementId || typeof window.gtag !== "function") {
    return;
  }
  const cleanPath = path || "/";
  const dedupeKey = `${cleanPath}|${title || ""}`;
  if (dedupeKey === lastTrackedPath) return;
  lastTrackedPath = dedupeKey;

  window.gtag("event", "page_view", {
    page_path: cleanPath,
    page_location: window.location.href,
    page_title: title || document.title
  });
}

export function trackEvent(
  name: string,
  params?: Record<string, string | number | boolean>
): void {
  if (typeof window === "undefined") return;
  if (typeof window.gtag === "function") {
    window.gtag("event", name, params || {});
  }
}
