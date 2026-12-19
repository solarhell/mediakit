import { useEffect, useRef } from "react";
import { normalizeAdsenseClient } from "../seo";

interface AdSlotProps {
  /** AdSense data-ad-slot numeric ID (from VITE_ADSENSE_SLOT_*). */
  slot?: string;
  /** Optional key to refresh slot cleanly on route transitions. */
  routeKey: string;
}

/**
 * Policy-compliant Google AdSense container.
 * Renders nothing unless both VITE_ADSENSE_CLIENT and slot are configured.
 */
export function AdSlot({ slot, routeKey }: AdSlotProps) {
  const insRef = useRef<HTMLModElement | null>(null);
  const client = normalizeAdsenseClient(import.meta.env.VITE_ADSENSE_CLIENT);
  const cleanSlot = (slot || "").trim();

  useEffect(() => {
    if (!client || !cleanSlot || typeof window === "undefined") return;

    // Ensure AdSense script exists even in non-SSG dev mode.
    if (!document.querySelector('script[src*="pagead2.googlesyndication.com/pagead/js/adsbygoogle.js"]')) {
      const s = document.createElement("script");
      s.async = true;
      s.crossOrigin = "anonymous";
      s.src = `https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js?client=${encodeURIComponent(client)}`;
      document.head.appendChild(s);
    }

    const ins = insRef.current;
    if (!ins || ins.dataset.adPushed === "1") return;
    ins.dataset.adPushed = "1";
    try {
      (window.adsbygoogle = window.adsbygoogle || []).push({});
    } catch {
      // Ignore AdSense push errors (e.g. ad blocker active)
    }
  }, [client, cleanSlot, routeKey]);

  if (!client || !cleanSlot) return null;

  return (
    <aside className="ad-slot" aria-label="Advertisement">
      <ins
        key={routeKey}
        ref={insRef}
        className="adsbygoogle"
        style={{ display: "block" }}
        data-ad-client={client}
        data-ad-slot={cleanSlot}
        data-ad-format="auto"
        data-full-width-responsive="true"
      />
    </aside>
  );
}
