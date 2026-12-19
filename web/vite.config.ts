import { execSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { cloudflare } from "@cloudflare/vite-plugin";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

function resolveAppVersion(): string {
  const fromEnv = (process.env.VITE_APP_VERSION || "").trim().replace(/^v/i, "");
  if (fromEnv) return fromEnv;
  try {
    const rootVersion = fs.readFileSync(path.resolve(__dirname, "../VERSION"), "utf8").trim();
    if (rootVersion) return rootVersion.replace(/^v/i, "");
  } catch {
    // fallback to package.json
  }
  try {
    const pkg = JSON.parse(fs.readFileSync(path.resolve(__dirname, "package.json"), "utf8")) as {
      version?: string;
    };
    if (pkg.version) return pkg.version.replace(/^v/i, "");
  } catch {
    // ignore
  }
  return "0.0.0";
}

function resolveAppCommit(): string {
  const fromEnv = (process.env.VITE_APP_COMMIT || "").trim();
  if (fromEnv) return fromEnv.slice(0, 12);
  try {
    return execSync("git rev-parse --short HEAD", {
      cwd: __dirname,
      stdio: ["ignore", "pipe", "ignore"]
    })
      .toString("utf8")
      .trim();
  } catch {
    return "";
  }
}

const appVersion = resolveAppVersion();
const appCommit = resolveAppCommit();

export default defineConfig(({ isSsrBuild }) => ({
  plugins: [react(), ...(isSsrBuild ? [] : [cloudflare()])],
  define: {
    __APP_VERSION__: JSON.stringify(appVersion),
    __APP_COMMIT__: JSON.stringify(appCommit)
  },
  server: {
    port: 5173
  }
}));
