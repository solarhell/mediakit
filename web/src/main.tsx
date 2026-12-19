import { StrictMode } from "react";
import { createRoot, hydrateRoot } from "react-dom/client";
import { I18nextProvider } from "react-i18next";
import { App } from "./App";
import { initAnalytics } from "./analytics";
import { DEFAULT_LANG, detectPreferredBrowserLang, initClientI18n } from "./i18n";
import { parseRoute } from "./routes";
import "./style.css";

initAnalytics();

const rootEl = document.getElementById("root")!;
const currentPath = window.location.pathname.replace(/\/+$/, "") || "/";
const ssrPath = rootEl.getAttribute("data-ssr-path");
const matchesSsr = Boolean(rootEl.firstElementChild) && ssrPath === currentPath;

const initialRoute = parseRoute(window.location.pathname);
const initialLang = matchesSsr
  ? (initialRoute.lang ?? DEFAULT_LANG)
  : (initialRoute.lang ?? detectPreferredBrowserLang());

const i18n = initClientI18n(initialLang);

const tree = (
  <StrictMode>
    <I18nextProvider i18n={i18n}>
      <App initialPath={window.location.pathname} />
    </I18nextProvider>
  </StrictMode>
);

if (matchesSsr) {
  hydrateRoot(rootEl, tree);
} else {
  rootEl.innerHTML = "";
  createRoot(rootEl).render(tree);
}
