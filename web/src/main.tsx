import { StrictMode } from "react";
import { createRoot, hydrateRoot } from "react-dom/client";
import { I18nextProvider } from "react-i18next";
import { App } from "./App";
import { initAnalytics } from "./analytics";
import { DEFAULT_LANG, initClientI18n } from "./i18n";
import { parseRoute } from "./routes";
import "./style.css";

initAnalytics();

const initialRoute = parseRoute(window.location.pathname);
const initialLang = initialRoute.lang ?? DEFAULT_LANG;
const i18n = initClientI18n(initialLang);

const rootEl = document.getElementById("root")!;
const tree = (
  <StrictMode>
    <I18nextProvider i18n={i18n}>
      <App initialPath={window.location.pathname} />
    </I18nextProvider>
  </StrictMode>
);

if (rootEl.firstElementChild) {
  hydrateRoot(rootEl, tree);
} else {
  createRoot(rootEl).render(tree);
}
