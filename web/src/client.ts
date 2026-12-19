import { Code, ConnectError, createClient, type Interceptor } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { MediaService } from "./gen/mediakit/v1/media_pb";
import { solvePowChallenge } from "./pow";

const baseUrl = import.meta.env.VITE_API_BASE_URL || "http://127.0.0.1:8080";

/**
 * Transparently solves adaptive SHA-256 PoW challenges returned in X-Mediakit-Pow-Challenge
 * for high-frequency callers without showing any CAPTCHA UI.
 */
const powInterceptor: Interceptor = (next) => async (req) => {
  try {
    return await next(req);
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.ResourceExhausted) {
      const challenge = err.metadata.get("x-mediakit-pow-challenge");
      if (challenge && !req.header.get("X-Mediakit-Pow")) {
        const solution = await solvePowChallenge(challenge);
        req.header.set("X-Mediakit-Pow", solution);
        return await next(req);
      }
    }
    throw err;
  }
};

const transport = createConnectTransport({
  baseUrl,
  // Enable HTTP GET for NO_SIDE_EFFECTS RPCs (Parse / ListPlatforms)
  // so Cloudflare Free CDN caches responses at the edge.
  useHttpGet: true,
  interceptors: [powInterceptor]
});

export const mediaClient = createClient(MediaService, transport);
