const BATCH_SIZE = 32;

function hasLeadingZeroBits(bytes: Uint8Array, bits: number): boolean {
  const fullBytes = Math.floor(bits / 8);
  const remBits = bits % 8;
  if (fullBytes > bytes.length || (fullBytes === bytes.length && remBits > 0)) {
    return false;
  }
  for (let i = 0; i < fullBytes; i++) {
    if (bytes[i] !== 0) return false;
  }
  if (remBits > 0) {
    const mask = (0xff << (8 - remBits)) & 0xff;
    if ((bytes[fullBytes] & mask) !== 0) return false;
  }
  return true;
}

/**
 * Solves a stateless HMAC-signed SHA-256 Proof-of-Work challenge issued by the gateway:
 *   challenge = "<saltHex>.<expiresUnix>.<difficulty>.<sigHex>"
 * Returns "<challenge>.<nonce>" where SHA-256("<saltHex>:<nonce>") has >= difficulty leading 0 bits.
 */
export async function solvePowChallenge(challenge: string): Promise<string> {
  const parts = challenge.trim().split(".");
  if (parts.length !== 4) {
    throw new Error("invalid pow challenge format");
  }
  const salt = parts[0];
  const difficulty = Number.parseInt(parts[2], 10);
  if (!salt || !Number.isFinite(difficulty) || difficulty < 8 || difficulty > 24) {
    throw new Error("invalid pow challenge difficulty");
  }
  if (typeof crypto === "undefined" || !crypto.subtle) {
    throw new Error("WebCrypto API unavailable");
  }

  const encoder = new TextEncoder();
  const maxAttempts = 1 << Math.min(difficulty + 5, 25);

  for (let base = 0; base < maxAttempts; base += BATCH_SIZE) {
    const jobs: Promise<ArrayBuffer>[] = [];
    for (let i = 0; i < BATCH_SIZE; i++) {
      jobs.push(crypto.subtle.digest("SHA-256", encoder.encode(`${salt}:${base + i}`)));
    }
    const digests = await Promise.all(jobs);
    for (let i = 0; i < digests.length; i++) {
      if (hasLeadingZeroBits(new Uint8Array(digests[i]), difficulty)) {
        return `${challenge.trim()}.${base + i}`;
      }
    }
  }
  throw new Error("pow solver exhausted attempts");
}
