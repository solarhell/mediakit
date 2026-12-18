# MediaKit

Self-hosted, edge-accelerated media parsing, downloading, and multi-region fetch/render platform.

## Architecture

- **`proto/`** — Single source of truth ConnectRPC Protobuf definitions (`buf`).
  - `mediakit.v1.MediaService`: Public API (`Parse` with `NO_SIDE_EFFECTS` for HTTP GET + Cloudflare Edge Caching, `ListPlatforms`).
  - `mediakit.v1.NodeService`: Internal multi-region node RPC (`ProxyFetch`, `ExtractDlp`, `RenderPage`, `Health`) usable by both the gateway and external Go/Rust services.
- **`backend/`** — Single Go binary (`connect-go`) running in `gateway`, `node`, or `all` mode:
  - Gateway: URL normalization, platform routing, multi-tier fallback (`node proxy` → `CF Kitesurf` → `yt-dlp`), circuit breaker, and AES-256-GCM signed proxy URL minting.
  - Node: HTTP proxy fetch, bounded `yt-dlp` subprocess pool, and Cloudflare Browser Run (`browser=kitesurf`) / self-hosted Kitesurf rendering.
- **`proxy-worker/`** — Ultra-thin Rust Cloudflare Worker (`workers-rs`, WASM) that validates AES-256-GCM tokens, blocks private IPs (SSRF guard), and streams `/stream`, `/img`, and `/hls` directly from upstream CDNs with zero egress cost on your origin servers.
- **`web/`** — Static TypeScript SPA (`@connectrpc/connect-web` + Vite) ready for Cloudflare Pages.

## Quick Start

```bash
# 1. Generate Go + TypeScript ConnectRPC code
make proto

# 2. Run Go gateway + node locally (all-in-one mode)
MEDIAKIT_PROXY_SECRET="0123456789abcdef0123456789abcdef" \
MEDIAKIT_PROXY_BASE_URL="http://127.0.0.1:8787" \
make dev-backend

# 3. Run web frontend
make dev-web

# 4. Run Rust CF Worker stream proxy locally (requires wrangler)
make dev-worker
```

## License

MIT
