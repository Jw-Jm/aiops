#!/bin/bash
# OpenBao 2.7 static seal prototype (work package 1, 2026-11-24 plan).
# Isolated throwaway container on the locked cluster image; proves:
#   P1 static init with recovery shares/threshold (record real response fields)
#   P2 service ready sealed=false with NO unseal API call
#   P3 process restart auto-unseals and previously written data is intact
# Secrets stay in ./secrets (gitignored); observations printed to stdout.
set -euo pipefail
cd "$(dirname "$0")"
IMAGE="ghcr.io/openbao/openbao@sha256:4ca9310dd2a50c746d4227f44058088ee0470a8470031ee3f09cc8b1a69dd7f6"
NAME=bao-static-proto
PORT=18200
BASE=http://127.0.0.1:$PORT

mkdir -p secrets data logs
[ -s secrets/unseal-proto-1.key ] || openssl rand -out secrets/unseal-proto-1.key 32

docker rm -f "$NAME" >/dev/null 2>&1 || true
docker run -d --name "$NAME" -p $PORT:8200 \
  -v "$PWD/config.hcl:/openbao/config/config.hcl:ro" \
  -v "$PWD/secrets:/openbao/secrets:ro" \
  -v "$PWD/data:/openbao/data" \
  "$IMAGE" server -config=/openbao/config/config.hcl >/dev/null
for _ in $(seq 1 60); do curl -sf $BASE/v1/sys/seal-status >/dev/null 2>&1 && break; sleep .3; done

INITIALIZED=$(curl -s $BASE/v1/sys/seal-status | python3 -c 'import sys,json;print(str(json.load(sys.stdin)["initialized"]).lower())')

if [ "$INITIALIZED" = "false" ]; then
  echo '== P1: seal-status before init =='
  curl -s $BASE/v1/sys/seal-status; echo; echo
  INIT=$(curl -s -X POST $BASE/v1/sys/init -d '{"recovery_shares":3,"recovery_threshold":2}')
  echo '== P1: init response structure (secret values redacted) =='
  echo "$INIT" | python3 -c '
import sys,json
d=json.load(sys.stdin)
out={k:("<list:%d>"%len(v) if isinstance(v,list) else v) for k,v in d.items() if k!="root_token"}
out["root_token_present"]=bool(d.get("root_token"))
print(json.dumps(out,indent=2))'
  echo "$INIT" | python3 -c 'import sys,json;print(json.load(sys.stdin)["root_token"])' > secrets/root.token
  chmod 600 secrets/root.token
  TOKEN=$(cat secrets/root.token)
  curl -s -H "X-Vault-Token: $TOKEN" -X POST $BASE/v1/sys/mounts/proto-kv \
    -d '{"type":"kv","options":{"version":"2"}}' >/dev/null
  curl -s -H "X-Vault-Token: $TOKEN" -X POST $BASE/v1/proto-kv/data/proto \
    -d '{"data":{"probe":"before-restart"}}' >/dev/null
else
  echo '== data dir already initialized; skipping init (rerun with fresh ./data for P1) =='
  TOKEN=$(cat secrets/root.token)
fi

echo
echo '== P2: seal-status after init, NO unseal API ever called =='
curl -s $BASE/v1/sys/seal-status; echo; echo

echo '== P3: restart container (same key file mounted) =='
docker restart "$NAME" >/dev/null
for _ in $(seq 1 60); do curl -sf $BASE/v1/sys/seal-status >/dev/null 2>&1 && break; sleep .3; done
curl -s $BASE/v1/sys/seal-status; echo; echo

echo '== P3: read back pre-restart data (no unseal API, no re-init) =='
curl -s -H "X-Vault-Token: $TOKEN" $BASE/v1/proto-kv/data/proto \
  | python3 -c 'import sys,json;print("readback:",json.load(sys.stdin)["data"]["data"])'

echo
echo '== teardown: container removed; ./data and ./secrets retained for fault-injection tests =='
docker rm -f "$NAME" >/dev/null
