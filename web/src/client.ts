import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { MediaService } from "./gen/mediakit/v1/media_pb";

const baseUrl = import.meta.env.VITE_API_BASE_URL || "http://127.0.0.1:8080";

const transport = createConnectTransport({
  baseUrl,
  // Enable HTTP GET for NO_SIDE_EFFECTS RPCs (Parse / ListPlatforms)
  // so Cloudflare Free CDN caches responses at the edge.
  useHttpGet: true
});

export const mediaClient = createClient(MediaService, transport);
