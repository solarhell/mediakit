use aes_gcm::{
    aead::{Aead, KeyInit, Payload as AeadPayload},
    Aes256Gcm, Nonce,
};
use base64::{engine::general_purpose::URL_SAFE_NO_PAD, Engine};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::collections::BTreeMap;
use std::net::{IpAddr, Ipv4Addr, Ipv6Addr};
use url::Url;

pub const TOKEN_VERSION: u8 = 1;
pub const TOKEN_AAD: &[u8] = b"mediakit-proxy-v1";
const NONCE_LEN: usize = 12;

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct TokenPayload {
    pub version: u8,
    pub url: String,
    #[serde(default)]
    pub headers: BTreeMap<String, String>,
    #[serde(default)]
    pub filename: String,
    pub kind: String,
    pub expires_at: i64,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub trace_id: String,
}

fn derive_cipher(secret: &str) -> Result<Aes256Gcm, String> {
    if secret.trim().is_empty() {
        return Err("PROXY_SECRET is not configured".to_string());
    }
    let key = Sha256::digest(secret.as_bytes());
    Aes256Gcm::new_from_slice(&key).map_err(|e| format!("cipher init failed: {e}"))
}

/// Decrypts base64url(nonce || ciphertext || tag) minted by the Go gateway.
pub fn open_token(secret: &str, token: &str, now_unix: i64) -> Result<TokenPayload, String> {
    let raw = URL_SAFE_NO_PAD
        .decode(token.as_bytes())
        .map_err(|e| format!("invalid base64url token: {e}"))?;
    if raw.len() <= NONCE_LEN + 16 {
        return Err("token too short".to_string());
    }

    let cipher = derive_cipher(secret)?;
    let nonce = Nonce::from_slice(&raw[..NONCE_LEN]);
    let plaintext = cipher
        .decrypt(
            nonce,
            AeadPayload {
                msg: &raw[NONCE_LEN..],
                aad: TOKEN_AAD,
            },
        )
        .map_err(|_| "token authentication failed".to_string())?;

    let payload: TokenPayload =
        serde_json::from_slice(&plaintext).map_err(|e| format!("invalid token json: {e}"))?;
    if payload.version != TOKEN_VERSION {
        return Err(format!("unsupported token version: {}", payload.version));
    }
    if payload.expires_at <= now_unix {
        return Err("token expired".to_string());
    }
    validate_public_url(&payload.url)?;
    Ok(payload)
}

/// Seals a TokenPayload with a caller-supplied 12-byte nonce (used for HLS segment rewriting and tests).
pub fn seal_token_with_nonce(
    secret: &str,
    payload: &TokenPayload,
    nonce_bytes: [u8; NONCE_LEN],
) -> Result<String, String> {
    let cipher = derive_cipher(secret)?;
    let raw_json = serde_json::to_vec(payload).map_err(|e| format!("json encode failed: {e}"))?;
    let nonce = Nonce::from_slice(&nonce_bytes);
    let ciphertext = cipher
        .encrypt(
            nonce,
            AeadPayload {
                msg: &raw_json,
                aad: TOKEN_AAD,
            },
        )
        .map_err(|_| "token encryption failed".to_string())?;

    let mut out = Vec::with_capacity(NONCE_LEN + ciphertext.len());
    out.extend_from_slice(&nonce_bytes);
    out.extend_from_slice(&ciphertext);
    Ok(URL_SAFE_NO_PAD.encode(out))
}

/// Rejects non-HTTP(S) schemes, localhost, and private/reserved IPv4/IPv6 ranges (SSRF protection).
pub fn validate_public_url(raw_url: &str) -> Result<Url, String> {
    let parsed = Url::parse(raw_url).map_err(|e| format!("invalid upstream url: {e}"))?;
    if parsed.scheme() != "http" && parsed.scheme() != "https" {
        return Err("only http and https schemes are allowed".to_string());
    }
    let host = parsed
        .host_str()
        .ok_or_else(|| "missing upstream host".to_string())?
        .to_ascii_lowercase();

    if host == "localhost" || host.ends_with(".localhost") || host.ends_with(".local") {
        return Err("blocked local hostname".to_string());
    }

    let trimmed = host.trim_start_matches('[').trim_end_matches(']');
    if let Ok(ip) = trimmed.parse::<IpAddr>() {
        if is_blocked_ip(ip) {
            return Err("blocked private or reserved ip".to_string());
        }
    }
    Ok(parsed)
}

fn is_blocked_ip(ip: IpAddr) -> bool {
    match ip {
        IpAddr::V4(v4) => is_blocked_ipv4(v4),
        IpAddr::V6(v6) => is_blocked_ipv6(v6),
    }
}

fn is_blocked_ipv4(ip: Ipv4Addr) -> bool {
    let [a, b, _, _] = ip.octets();
    a == 0
        || a == 10
        || a == 127
        || (a == 100 && (64..=127).contains(&b))
        || (a == 169 && b == 254)
        || (a == 172 && (16..=31).contains(&b))
        || (a == 192 && (b == 0 || b == 168))
        || (a == 198 && (b == 18 || b == 19))
        || a >= 224
}

fn is_blocked_ipv6(ip: Ipv6Addr) -> bool {
    ip.is_loopback()
        || ip.is_unspecified()
        || ip.is_multicast()
        || (ip.segments()[0] & 0xfe00) == 0xfc00 // fc00::/7 unique local
        || (ip.segments()[0] & 0xffc0) == 0xfe80 // fe80::/10 link-local
        || ip.to_ipv4_mapped().map(is_blocked_ipv4).unwrap_or(false)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn round_trip_and_expiry() {
        let secret = "test-shared-secret-0123456789";
        let mut headers = BTreeMap::new();
        headers.insert("Referer".to_string(), "https://www.bilibili.com/".to_string());

        let payload = TokenPayload {
            version: TOKEN_VERSION,
            url: "https://cdn.example.com/video.mp4".to_string(),
            headers,
            filename: "demo.mp4".to_string(),
            kind: "stream".to_string(),
            expires_at: 1_800_000_000,
            trace_id: "4bf92f3577b34da6a3ce929d0e0e4736".to_string(),
        };

        let tok = seal_token_with_nonce(secret, &payload, [7u8; NONCE_LEN]).unwrap();
        let opened = open_token(secret, &tok, 1_799_999_000).unwrap();
        assert_eq!(opened, payload);

        let expired = open_token(secret, &tok, 1_800_000_001);
        assert!(expired.is_err());
    }

    #[test]
    fn blocks_ssrf_targets() {
        assert!(validate_public_url("http://127.0.0.1/secret").is_err());
        assert!(validate_public_url("http://169.254.169.254/latest/meta-data").is_err());
        assert!(validate_public_url("http://10.10.10.1/admin").is_err());
        assert!(validate_public_url("http://localhost:8080/").is_err());
        assert!(validate_public_url("http://[::1]/").is_err());
        assert!(validate_public_url("https://cdn.example.com/ok.mp4").is_ok());
    }
}
