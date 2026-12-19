#!/usr/bin/env bash
# Zero-downtime dual-slot (@a/@b) handover deploy helper for MediaKit.
# Usage: hot-deploy.sh <mediakit-gateway|mediakit-node> [healthz_url]
set -euo pipefail

SERVICE="${1:?usage: hot-deploy.sh <mediakit-gateway|mediakit-node> [healthz_url]}"
HEALTHZ_URL="${2:-}"
if [ -z "$HEALTHZ_URL" ]; then
  if [ "$SERVICE" = "mediakit-gateway" ]; then
    HEALTHZ_URL="http://127.0.0.1:8080/healthz"
  else
    HEALTHZ_URL="http://127.0.0.1:8081/healthz"
  fi
fi

ACTIVE_SLOT=""
if systemctl is-active --quiet "${SERVICE}@a"; then
  ACTIVE_SLOT="a"
  NEXT_SLOT="b"
elif systemctl is-active --quiet "${SERVICE}@b"; then
  ACTIVE_SLOT="b"
  NEXT_SLOT="a"
else
  NEXT_SLOT="a"
fi

echo "Starting ${SERVICE}@${NEXT_SLOT} (previous active slot: ${ACTIVE_SLOT:-none})..."
systemctl start "${SERVICE}@${NEXT_SLOT}"

# Wait up to 10s for the new slot to report itself healthy on /healthz.
OK=0
for _ in $(seq 1 20); do
  if ! systemctl is-active --quiet "${SERVICE}@${NEXT_SLOT}"; then
    echo "ERROR: ${SERVICE}@${NEXT_SLOT} exited prematurely; previous slot remains active." >&2
    exit 1
  fi
  if curl -fsS "$HEALTHZ_URL" | grep -q "\"slot\":\"${NEXT_SLOT}\""; then
    OK=1
    break
  fi
  sleep 0.5
done

if [ "$OK" -ne 1 ]; then
  echo "ERROR: ${SERVICE}@${NEXT_SLOT} did not take over ${HEALTHZ_URL} within timeout." >&2
  systemctl stop "${SERVICE}@${NEXT_SLOT}" || true
  exit 1
fi

systemctl enable "${SERVICE}@${NEXT_SLOT}" >/dev/null 2>&1 || true
if [ -n "$ACTIVE_SLOT" ]; then
  systemctl disable "${SERVICE}@${ACTIVE_SLOT}" >/dev/null 2>&1 || true
  # Old slot normally drains and exits 0 after ACK; ensure it is stopped cleanly.
  systemctl stop "${SERVICE}@${ACTIVE_SLOT}" >/dev/null 2>&1 || true
fi

echo "Handover complete -> ${SERVICE}@${NEXT_SLOT}:"
curl -fsS "$HEALTHZ_URL"
echo ""
