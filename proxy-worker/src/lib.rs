pub mod token;

use sha2::{Digest, Sha256};
use token::{open_token, seal_token_with_nonce, validate_public_url, TokenPayload, TOKEN_VERSION};
use url::Url;
use worker::*;

const DEFAULT_BROWSER_UA: &str = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36";

#[event(fetch)]
async fn fetch(req: Request, env: Env, _ctx: Context) -> Result<Response> {
    let started_ms = Date::now().as_millis();
    let url = req.url()?;
    let path = url.path().to_string();
    let cf_ray = req
        .headers()
        .get("cf-ray")
        .ok()
        .flatten()
        .unwrap_or_default();
    let req_id = req
        .headers()
        .get("x-request-id")
        .ok()
        .flatten()
        .filter(|v| !v.trim().is_empty())
        .unwrap_or_else(|| {
            if cf_ray.is_empty() {
                "cf-proxy".to_string()
            } else {
                format!("cf-{cf_ray}")
            }
        });
    let mut trace_id = extract_incoming_trace_id(&req);

    if path == "/healthz" {
        return Ok(with_trace_headers(
            Response::ok(r#"{"ok":true}"#)?,
            &req_id,
            &trace_id,
        ));
    }

    if req.method() == Method::Options {
        return Ok(with_trace_headers(
            with_cors(Response::empty()?.with_status(204)),
            &req_id,
            &trace_id,
        ));
    }

    if req.method() != Method::Get && req.method() != Method::Head {
        return Ok(with_trace_headers(
            Response::error("Method Not Allowed", 405)?,
            &req_id,
            &trace_id,
        ));
    }

    // Optional third-party hotlink guard: only rejects requests that carry a Referer header
    // pointing to a foreign domain outside ALLOWED_REFERER_HOSTS (empty Referer is allowed
    // so direct browser downloads, rel=noreferrer, and native download managers keep working).
    if let Ok(allowed_raw) = env.var("ALLOWED_REFERER_HOSTS") {
        let allowed_hosts = allowed_raw.to_string();
        if !allowed_hosts.trim().is_empty() && !is_referer_allowed(&req, &allowed_hosts) {
            log_proxy_event(&path, &req_id, &trace_id, "", 403, started_ms, &cf_ray, Some("hotlink blocked"));
            return Ok(with_trace_headers(
                Response::error("Hotlinking not allowed", 403)?,
                &req_id,
                &trace_id,
            ));
        }
    }

    let secret = match env.secret("PROXY_SECRET").or_else(|_| env.var("PROXY_SECRET")) {
        Ok(val) => val.to_string(),
        Err(_) => {
            return Ok(with_trace_headers(
                Response::error("PROXY_SECRET not configured", 503)?,
                &req_id,
                &trace_id,
            ));
        }
    };

    let tok = match url
        .query_pairs()
        .find(|(k, _)| k == "token")
        .map(|(_, v)| v.into_owned())
    {
        Some(t) if !t.is_empty() => t,
        _ => {
            return Ok(with_trace_headers(
                Response::error("missing token parameter", 400)?,
                &req_id,
                &trace_id,
            ));
        }
    };

    let now_unix = (Date::now().as_millis() / 1000) as i64;
    let payload = match open_token(&secret, &tok, now_unix) {
        Ok(p) => p,
        Err(msg) => {
            log_proxy_event(&path, &req_id, &trace_id, "", 403, started_ms, &cf_ray, Some(&msg));
            return Ok(with_trace_headers(
                Response::error(msg, 403)?,
                &req_id,
                &trace_id,
            ));
        }
    };

    if !payload.trace_id.is_empty() {
        trace_id = payload.trace_id.clone();
    }
    let upstream_host = Url::parse(&payload.url)
        .ok()
        .and_then(|u| u.host_str().map(|s| s.to_string()))
        .unwrap_or_default();

    let inline = url
        .query_pairs()
        .any(|(k, v)| k == "inline" && (v == "1" || v.eq_ignore_ascii_case("true")));

    let result = match path.as_str() {
        "/stream" => proxy_binary(&req, &payload, false, inline).await,
        "/img" => proxy_binary(&req, &payload, true, true).await,
        "/hls" => proxy_hls(&url, &secret, &payload).await,
        _ => Response::error("Not Found", 404),
    };

    match result {
        Ok(resp) => {
            let status = resp.status_code();
            log_proxy_event(
                &path,
                &req_id,
                &trace_id,
                &upstream_host,
                status,
                started_ms,
                &cf_ray,
                None,
            );
            Ok(with_trace_headers(resp, &req_id, &trace_id))
        }
        Err(err) => {
            let err_str = err.to_string();
            log_proxy_event(
                &path,
                &req_id,
                &trace_id,
                &upstream_host,
                502,
                started_ms,
                &cf_ray,
                Some(&err_str),
            );
            Err(err)
        }
    }
}

async fn proxy_binary(
    req: &Request,
    payload: &TokenPayload,
    is_image: bool,
    inline: bool,
) -> Result<Response> {
    let headers = build_upstream_headers(req, payload)?;
    let mut init = RequestInit::new();
    init.with_method(req.method());
    init.with_headers(headers);

    let upstream_req = Request::new_with_init(&payload.url, &init)?;
    let upstream_resp = Fetch::Request(upstream_req).send().await?;

    let resp_headers = Headers::new();
    let mut has_accept_ranges = false;
    for header_name in [
        "content-type",
        "content-length",
        "content-range",
        "accept-ranges",
        "etag",
        "last-modified",
    ] {
        if let Ok(Some(val)) = upstream_resp.headers().get(header_name) {
            if header_name == "accept-ranges" {
                has_accept_ranges = true;
            }
            resp_headers.set(header_name, &val)?;
        }
    }

    if is_image {
        resp_headers.set("cache-control", "public, max-age=86400")?;
    } else {
        let status = upstream_resp.status_code();
        if !has_accept_ranges && (status == 200 || status == 206) {
            resp_headers.set("accept-ranges", "bytes")?;
        }
        if inline {
            resp_headers.set("cache-control", "public, max-age=300")?;
            resp_headers.set("content-disposition", "inline")?;
        } else {
            resp_headers.set("cache-control", "private, max-age=300")?;
            if !payload.filename.is_empty() {
                let encoded = percent_encode_filename(&payload.filename);
                resp_headers.set(
                    "content-disposition",
                    &format!("attachment; filename*=UTF-8''{encoded}"),
                )?;
            }
        }
    }

    let resp = upstream_resp.with_headers(resp_headers);
    Ok(with_cors(resp))
}

async fn proxy_hls(worker_url: &Url, secret: &str, payload: &TokenPayload) -> Result<Response> {
    let headers = Headers::new();
    let mut has_ua = false;
    for (k, v) in &payload.headers {
        if k.eq_ignore_ascii_case("user-agent") {
            has_ua = true;
        }
        headers.set(k, v)?;
    }
    if !has_ua {
        headers.set("user-agent", DEFAULT_BROWSER_UA)?;
    }
    let mut init = RequestInit::new();
    init.with_method(Method::Get);
    init.with_headers(headers);

    let upstream_req = Request::new_with_init(&payload.url, &init)?;
    let mut upstream_resp = Fetch::Request(upstream_req).send().await?;
    let body = upstream_resp.text().await?;

    let base_upstream = Url::parse(&payload.url).map_err(|e| Error::RustError(e.to_string()))?;
    let origin = worker_url.origin().ascii_serialization();

    let mut rewritten = String::with_capacity(body.len() * 2);
    for (idx, line) in body.lines().enumerate() {
        let trimmed = line.trim();
        if trimmed.is_empty() || trimmed.starts_with('#') {
            rewritten.push_str(line);
            rewritten.push('\n');
            continue;
        }
        let resolved = match base_upstream.join(trimmed) {
            Ok(u) if validate_public_url(u.as_str()).is_ok() => u,
            _ => {
                rewritten.push_str(line);
                rewritten.push('\n');
                continue;
            }
        };
        let is_playlist = resolved.path().to_ascii_lowercase().ends_with(".m3u8");
        let child_kind = if is_playlist { "hls" } else { "stream" };
        let child_payload = TokenPayload {
            version: TOKEN_VERSION,
            url: resolved.to_string(),
            headers: payload.headers.clone(),
            filename: String::new(),
            kind: child_kind.to_string(),
            expires_at: payload.expires_at,
            trace_id: payload.trace_id.clone(),
        };
        // Deterministic unique nonce per segment within the playlist expiry window.
        let nonce_hash = Sha256::digest(format!("{}:{}:{}", payload.expires_at, idx, resolved));
        let mut nonce = [0u8; 12];
        nonce.copy_from_slice(&nonce_hash[..12]);

        if let Ok(tok) = seal_token_with_nonce(secret, &child_payload, nonce) {
            rewritten.push_str(&format!("{origin}/{child_kind}?token={tok}\n"));
        } else {
            rewritten.push_str(line);
            rewritten.push('\n');
        }
    }

    let resp_headers = Headers::new();
    resp_headers.set("content-type", "application/vnd.apple.mpegurl")?;
    resp_headers.set("cache-control", "private, no-store")?;
    let resp = Response::ok(rewritten)?.with_headers(resp_headers);
    Ok(with_cors(resp))
}

fn build_upstream_headers(req: &Request, payload: &TokenPayload) -> Result<Headers> {
    let headers = Headers::new();
    let mut has_ua = false;
    for (k, v) in &payload.headers {
        if k.eq_ignore_ascii_case("user-agent") {
            has_ua = true;
        }
        headers.set(k, v)?;
    }
    if !has_ua {
        headers.set("user-agent", DEFAULT_BROWSER_UA)?;
    }
    if let Ok(Some(range)) = req.headers().get("range") {
        headers.set("range", &range)?;
    }
    Ok(headers)
}

fn with_cors(mut resp: Response) -> Response {
    let _ = resp.headers_mut().set("access-control-allow-origin", "*");
    let _ = resp
        .headers_mut()
        .set("access-control-allow-methods", "GET, HEAD, OPTIONS");
    let _ = resp
        .headers_mut()
        .set("access-control-allow-headers", "Range, X-Request-ID, traceparent");
    let _ = resp.headers_mut().set(
        "access-control-expose-headers",
        "Content-Range, Content-Length, Accept-Ranges, X-Request-ID, X-Trace-ID",
    );
    resp
}

fn with_trace_headers(mut resp: Response, req_id: &str, trace_id: &str) -> Response {
    if !req_id.is_empty() {
        let _ = resp.headers_mut().set("x-request-id", req_id);
    }
    if !trace_id.is_empty() {
        let _ = resp.headers_mut().set("x-trace-id", trace_id);
    }
    resp
}

fn extract_incoming_trace_id(req: &Request) -> String {
    if let Ok(Some(tp)) = req.headers().get("traceparent") {
        let parts: Vec<&str> = tp.trim().split('-').collect();
        if parts.len() == 4 && parts[1].len() == 32 {
            return parts[1].to_ascii_lowercase();
        }
    }
    if let Ok(Some(tid)) = req.headers().get("x-trace-id") {
        let trimmed = tid.trim();
        if trimmed.len() == 32 {
            return trimmed.to_ascii_lowercase();
        }
    }
    String::new()
}

#[allow(clippy::too_many_arguments)]
fn log_proxy_event(
    route: &str,
    request_id: &str,
    trace_id: &str,
    upstream_host: &str,
    status: u16,
    started_ms: u64,
    cf_ray: &str,
    error: Option<&str>,
) {
    let duration_ms = Date::now().as_millis().saturating_sub(started_ms);
    let record = serde_json::json!({
        "msg": "proxy_request",
        "route": route,
        "request_id": request_id,
        "trace_id": trace_id,
        "upstream_host": upstream_host,
        "status": status,
        "duration_ms": duration_ms,
        "cf_ray": cf_ray,
        "error": error.unwrap_or(""),
    });
    console_log!("{}", record);
}

fn is_referer_allowed(req: &Request, allowed_csv: &str) -> bool {
    let referer = match req.headers().get("referer") {
        Ok(Some(v)) if !v.trim().is_empty() => v,
        _ => return true,
    };
    let host = match Url::parse(&referer).ok().and_then(|u| u.host_str().map(|h| h.to_ascii_lowercase())) {
        Some(h) if !h.is_empty() => h,
        _ => return true,
    };
    allowed_csv.split(',').any(|raw| {
        let pat = raw.trim().to_ascii_lowercase();
        if pat.is_empty() {
            return false;
        }
        host == pat || host.ends_with(&format!(".{pat}"))
    })
}

fn percent_encode_filename(input: &str) -> String {
    let mut out = String::with_capacity(input.len() * 2);
    for b in input.bytes() {
        if b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_' | b'.' | b'~') {
            out.push(b as char);
        } else {
            out.push_str(&format!("%{b:02X}"));
        }
    }
    out
}
