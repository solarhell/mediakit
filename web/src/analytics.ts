declare global {
  interface Window {
    dataLayer?: unknown[];
    gtag?: (...args: unknown[]) => void;
  }
}

let initialized = false;

/**
 * Initializes Google Analytics 4 when VITE_GA_MEASUREMENT_ID (e.g. G-XXXXXXXXXX) is configured.
 * No-op when unset so local dev and forks stay clean.
 */
export function initAnalytics(): void {
  if (initialized) return;
  const id = (import.meta.env.VITE_GA_MEASUREMENT_ID || "").trim();
  if (!id) return;
  initialized = true;

  window.dataLayer = window.dataLayer || [];
  window.gtag = function gtag(...args: unknown[]) {
    window.dataLayer?.push(args);
  };
  window.gtag("js", new Date());
  window.gtag("config", id, { anonymize_ip: true });

  const script = document.createElement("script");
  script.async = true;
  script.src = `https://www.googletagmanager.com/gtag/js?id=${encodeURIComponent(id)}`;
  document.head.appendChild(script);
}

export function trackEvent(name: string, params?: Record<string, string | number | boolean>): void {
  if (typeof window.gtag === "function") {
    window.gtag("event", name, params || {});
  }
}
