#!/usr/bin/env bash
# One-command local setup: gateway + scoped token for one machine.
# Requires: vxkey on PATH, a Virtax control API reachable at VXKEY_UPSTREAM,
# and the cluster API key in a file readable by this user.
#
#   VXKEY_UPSTREAM=10.0.0.2:7400 \
#   VXKEY_ROOT_KEY_FILE=/path/to/api-key \
#   VXKEY_MACHINE=mch_... \
#     scripts/quickstart.sh
#
# Stop the gateway: scripts/quickstart.sh stop
set -euo pipefail

state="${VXKEY_STATE_DIR:-$HOME/.config/vxkey}"
pidfile="$state/gateway.pid"

stop_gateway() {
  if [ -r "$pidfile" ]; then
    pid=$(cat "$pidfile")
    if kill -0 "$pid" 2>/dev/null; then kill "$pid"; echo "gateway stopped"; fi
    rm -f "$pidfile"
  else
    echo "no gateway pid file at $pidfile"
  fi
}

if [ "${1:-up}" = "stop" ]; then stop_gateway; exit 0; fi
if [ "${1:-up}" != "up" ]; then echo "usage: $0 [up|stop]" >&2; exit 2; fi

: "${VXKEY_UPSTREAM:?set VXKEY_UPSTREAM to the Virtax control API host:port (for example 10.0.0.2:7400)}"
: "${VXKEY_ROOT_KEY_FILE:?set VXKEY_ROOT_KEY_FILE to a file holding the cluster API key}"
: "${VXKEY_MACHINE:?set VXKEY_MACHINE to the machine ID this token may use}"
command -v vxkey >/dev/null || { echo "vxkey not on PATH; install it first" >&2; exit 1; }
[ -r "$VXKEY_ROOT_KEY_FILE" ] || { echo "cannot read $VXKEY_ROOT_KEY_FILE" >&2; exit 1; }

mkdir -p "$state"
chmod 700 "$state"
if [ ! -f "$state/private.key" ]; then
  vxkey keygen --out-dir "$state"
fi
chmod 600 "$state/private.key" "$state/token" 2>/dev/null || true

if [ -r "$pidfile" ] && kill -0 "$(cat "$pidfile")" 2>/dev/null; then
  echo "gateway already running (pid $(cat "$pidfile"))"
else
  # Key goes through the environment, never argv or a log line.
  VXKEY_UPSTREAM_KEY="$(cat "$VXKEY_ROOT_KEY_FILE")" \
  nohup vxkey serve \
    --upstream "$VXKEY_UPSTREAM" \
    --listen "${VXKEY_LISTEN:-127.0.0.1:7400}" \
    --pubkey "$state/public.key" \
    --audit-log "$state/audit.jsonl" \
    --revoke-file "$state/revoked.json" \
    --admin-sock "$state/admin.sock" \
    >>"$state/gateway.log" 2>&1 &
  pid=$!
  echo "$pid" > "$pidfile"
  sleep 0.5
  if ! kill -0 "$pid" 2>/dev/null; then
    echo "gateway failed to start; see $state/gateway.log" >&2
    exit 1
  fi
  echo "gateway started (pid $pid), log: $state/gateway.log"
fi

vxkey mint \
  --key "$state/private.key" \
  --ttl "${VXKEY_TTL:-1h}" \
  --sub "${VXKEY_SUB:-quickstart}" \
  --method /virtax.control.machine.Machine/Get \
  --method /virtax.control.inside.Inside/Exec \
  --machine "$VXKEY_MACHINE" \
  --out "$state/token" >/dev/null

cat <<EOF
Token saved: $state/token (machine $VXKEY_MACHINE, TTL ${VXKEY_TTL:-1h})

Use it from a shell:

  export VIRTAX_API=${VXKEY_API_HOST:-localhost}
  export VIRTAX_API_KEY="\$(cat $state/token)"
  vx machine get $VXKEY_MACHINE

The client must reach the gateway on port 7400. Stop with: $0 stop
Audit log: $state/audit.jsonl
EOF
