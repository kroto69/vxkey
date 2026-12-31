#!/usr/bin/env bash
# vxkey-up — interactive setup for the gateway side.
# It asks for the cluster API key, lets you pick a machine, starts vxkey,
# and writes client.sh (two exports) for the client machine.
#
# Non-interactive: set VXKEY_UPSTREAM, VXKEY_ROOT_KEY_FILE, VXKEY_MACHINE,
# VXKEY_CLIENT_HOST (optional). Existing answers are reused from the state dir.
# Stop the gateway: vxkey-up stop
set -euo pipefail

state="${VXKEY_STATE_DIR:-$HOME/.config/vxkey}"
pidfile="$state/gateway.pid"
mkdir -p "$state"
chmod 700 "$state"

usage() {
  cat <<EOF
vxkey-up — set up vxkey in one go

  vxkey-up          set up or refresh the token
  vxkey-up stop     stop the gateway

State directory: $state
EOF
}

stop_gateway() {
  if [ -r "$pidfile" ]; then
    pid=$(cat "$pidfile")
    if kill -0 "$pid" 2>/dev/null; then kill "$pid"; echo "gateway stopped"; fi
    rm -f "$pidfile"
  else
    echo "no gateway pid file at $pidfile"
  fi
}

case "${1:-up}" in
  stop|down) stop_gateway; exit 0 ;;
  up) ;;
  -h|--help|help) usage; exit 0 ;;
  *) usage >&2; exit 2 ;;
esac

if ! command -v vxkey >/dev/null; then
  echo "vxkey is not installed. Install it with:" >&2
  echo "  curl -fsSL https://raw.githubusercontent.com/kroto69/vxkey/master/scripts/install.sh | sh" >&2
  exit 1
fi

ask() {
  printf '%s' "$1" >&2
  IFS= read -r answer || answer=""
}
ask_secret() {
  printf '%s' "$1" >&2
  IFS= read -rs answer || answer=""
  printf '\n' >&2
}

# 1. Where the real Virtax control API is.
upstream="${VXKEY_UPSTREAM:-}"
[ -n "$upstream" ] || upstream="$(cat "$state/upstream" 2>/dev/null || true)"
if [ -z "$upstream" ] && [ -n "${VIRTAX_API:-}" ]; then
  upstream="${VIRTAX_API#*://}"
  upstream="${upstream%%/*}"
  case "$upstream" in *:*) ;; *) upstream="$upstream:7400" ;; esac
fi
if [ -z "$upstream" ]; then
  ask "Virtax control API address (host:port, e.g. 10.0.0.2:7400): "
  upstream="$answer"
fi
[ -n "$upstream" ] || { echo "an API address is required" >&2; exit 1; }
printf '%s\n' "$upstream" > "$state/upstream"

# 2. The cluster API key. Read from a file, an env var, or typed hidden.
key=""
if [ -n "${VXKEY_ROOT_KEY_FILE:-}" ]; then
  key="$(cat "$VXKEY_ROOT_KEY_FILE")"
elif [ -r "$state/upstream.key" ]; then
  key="$(cat "$state/upstream.key")"
elif [ -n "${VIRTAX_API_KEY:-}" ]; then
  key="$VIRTAX_API_KEY"
fi
if [ -z "$key" ]; then
  ask_secret "Cluster API key (hidden, paste and press Enter): "
  key="$answer"
fi
[ -n "$key" ] || { echo "the cluster API key is required" >&2; exit 1; }
case "$key" in
  tok_*) echo "that looks like a vxkey token; paste the cluster API key instead" >&2; exit 1 ;;
esac
(umask 077; printf '%s' "$key" > "$state/upstream.key")
chmod 600 "$state/upstream.key"

api_host="${VIRTAX_API:-${upstream%:*}}"
api_host="${api_host#*://}"; api_host="${api_host%%/*}"

# 3. Which machines the token may use. Pick from the live list when vx exists.
machines="${VXKEY_MACHINE:-${VXKEY_MACHINES:-}}"
[ -n "$machines" ] || machines="$(cat "$state/machines" 2>/dev/null || true)"
table=""
resolve_machines() {
  raw="$1"
  out=""
  set -f
  for tok in $(printf '%s' "$raw" | tr ',' ' '); do
    if [ "$tok" = "all" ] && [ -n "$table" ]; then
      ids="$(printf '%s\n' "$table" | awk 'NR>1 && $1 ~ /^mch_/ {print $1}')"
    elif printf '%s' "$tok" | grep -qE '^[0-9]+$' && [ -n "$table" ]; then
      ids="$(printf '%s\n' "$table" | awk -v n="$tok" 'NR>1 && $1 ~ /^mch_/ {c++; if (c==n) print $1}')"
      [ -n "$ids" ] || { echo "no machine number $tok" >&2; set +f; return 1; }
    else
      ids="$tok"
    fi
    for id in $ids; do
      [ -n "$id" ] || continue
      case ",$out," in *",$id,"*) ;; *) out="${out:+$out,}$id" ;; esac
    done
  done
  set +f
  printf '%s' "$out"
}
if [ -z "$machines" ]; then
  if command -v vx >/dev/null 2>&1; then
    if table=$(VIRTAX_API="$api_host" VIRTAX_API_KEY="$key" vx machine list 2>"$state/vx.err"); then
      if printf '%s\n' "$table" | awk 'NR>1 && $1 ~ /^mch_/ {found=1} END {exit !found}'; then
        echo "Machines:" >&2
        printf '%s\n' "$table" | awk 'NR>1 && $1 ~ /^mch_/ {printf "  %d) %-16s %s  %s\n", ++n, $2, $1, $4}' >&2
        ask "Choose machines by number or ID (comma-separated, or 'all') [1]: "
        machines="$(resolve_machines "${answer:-1}")"
      fi
    else
      echo "note: could not list machines ($(head -1 "$state/vx.err" 2>/dev/null)); enter IDs manually" >&2
    fi
  fi
  if [ -z "$machines" ]; then
    ask "Machine IDs to allow (comma-separated, mch_...): "
    machines="$(resolve_machines "$answer")"
  fi
fi
[ -n "$machines" ] || { echo "at least one machine ID is required" >&2; exit 1; }
printf '%s\n' "$machines" > "$state/machines"

# 4. Where clients find the gateway. localhost = same machine only.
clienthost="${VXKEY_CLIENT_HOST:-}"
[ -n "$clienthost" ] || clienthost="$(cat "$state/client-host" 2>/dev/null || true)"
if [ -z "$clienthost" ]; then
  ask "Address other machines use to reach this gateway (empty = localhost only): "
  clienthost="$answer"
fi
clienthost="${clienthost#*://}"
clienthost="${clienthost%%/*}"
clienthost="${clienthost%:7400}"
[ -n "$clienthost" ] || clienthost="localhost"
printf '%s\n' "$clienthost" > "$state/client-host"
if [ "$clienthost" = "localhost" ] || [ "$clienthost" = "127.0.0.1" ]; then
  listen="${VXKEY_LISTEN:-127.0.0.1:7400}"
else
  listen="${VXKEY_LISTEN:-0.0.0.0:7400}"
fi
printf '%s\n' "$listen" > "$state/listen"

hash() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum; else shasum -a 256; fi
}
fingerprint="$(printf '%s\n%s\n%s' "$upstream" "$listen" "$key" | hash | awk '{print $1}')"
oldfp="$(cat "$state/config.fp" 2>/dev/null || true)"

if [ -r "$pidfile" ] && kill -0 "$(cat "$pidfile")" 2>/dev/null; then
  if [ -z "$oldfp" ] || [ "$oldfp" != "$fingerprint" ]; then
    stop_gateway
  fi
fi

if [ ! -f "$state/private.key" ]; then
  vxkey keygen --out-dir "$state"
fi
chmod 600 "$state/private.key" "$state/token" 2>/dev/null || true

if [ -r "$pidfile" ] && kill -0 "$(cat "$pidfile")" 2>/dev/null; then
  echo "gateway already running (pid $(cat "$pidfile"))"
else
  # The key goes through the environment, never argv or a log line.
  VXKEY_UPSTREAM_KEY="$key" nohup vxkey serve \
    --upstream "$upstream" \
    --listen "$listen" \
    --pubkey "$state/public.key" \
    --audit-log "$state/audit.jsonl" \
    --revoke-file "$state/revoked.json" \
    --admin-sock "$state/admin.sock" \
    >>"$state/gateway.log" 2>&1 &
  pid=$!
  echo "$pid" > "$pidfile"
  printf '%s\n' "$fingerprint" > "$state/config.fp"
  sleep 0.5
  if ! kill -0 "$pid" 2>/dev/null; then
    echo "gateway failed to start; see $state/gateway.log" >&2
    exit 1
  fi
  echo "gateway started (pid $pid), log: $state/gateway.log"
fi

set -- --key "$state/private.key" \
  --ttl "${VXKEY_TTL:-1h}" \
  --sub "${VXKEY_SUB:-quickstart}" \
  --method /virtax.control.machine.Machine/Get \
  --method /virtax.control.inside.Inside/Exec
for m in $(printf '%s' "$machines" | tr ',' ' '); do set -- "$@" --machine "$m"; done
vxkey mint "$@" --out "$state/token" >/dev/null
chmod 600 "$state/token"

first_machine="${machines%%,*}"
machine_count="$(printf '%s' "$machines" | tr ',' '\n' | grep -c . || true)"
token="$(cat "$state/token")"
(umask 077; cat > "$state/client.sh" <<EOF
# vxkey client settings. Source this on the client machine.
# Token expires in ${VXKEY_TTL:-1h} or when revoked.
export VIRTAX_API='$clienthost'
export VIRTAX_API_KEY='$token'
EOF
)
chmod 600 "$state/client.sh"

cat <<EOF
Ready.

Gateway:  $upstream via $listen
Machines ($machine_count): $machines (Get and Exec only)
Token:    ${VXKEY_TTL:-1h}, stored in $state/client.sh
Audit:    $state/audit.jsonl

Client machine (side B):
  1. copy $state/client.sh to the client
  2. source client.sh
  3. vx machine get $first_machine

Refresh the token later with: vxkey-up
Stop the gateway:            vxkey-up stop
EOF
if [ "$listen" = "127.0.0.1:7400" ]; then
  echo
  echo "Same-machine test: source $state/client.sh"
else
  echo
  echo "Clients must reach $clienthost on port 7400; vxkey speaks plain HTTP/2 (no TLS)."
fi
