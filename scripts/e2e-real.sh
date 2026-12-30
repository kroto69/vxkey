#!/usr/bin/env bash
# Real-cluster end-to-end check for vxkey.
#
# Runs on the Virtax host (or any host that can reach the control API) against a
# running vxkey gateway. Every block below is a real CLI call, not a fixture.
#
# Requires, in the environment:
#   VIRTAX_API        DNS name the client dials (it must resolve to the gateway)
#   VIRTAX_API_KEY    vxkey token (scope: Machine/Get + Inside/Exec on $MACHINE_A)
#   MACHINE_A         machine id inside the token's scope
#   MACHINE_B         machine id outside it
# Optional:
#   VX=               path to the vx CLI (default: vx)
#   VXKEY=            path to the vxkey binary (default: vxkey)
#   PUBKEY=           vxkey public key, for verify (default: public.key)
#   AUDIT=            gateway audit log readable by this user (else that step is skipped)
#   ADMIN_SOCK=       gateway admin socket (default: /tmp/gw/admin.sock)
set -uo pipefail
VX=${VX:-vx}
VXKEY=${VXKEY:-vxkey}
PUBKEY=${PUBKEY:-public.key}
ADMIN_SOCK=${ADMIN_SOCK:-/tmp/gw/admin.sock}

step() { printf '\n### %s\n' "$1"; }
show() { printf '$ %s\n' "$*"; "$@" 2>&1; printf '(exit %s)\n' "$?"; }

step "client, and an unscoped call that the token does not allow"
show "$VX" version
show "$VX" node list --json

step "1. allowed call returns real backend data"
show "$VX" machine get "$MACHINE_A" --json

step "2. same method, object outside the token"
show "$VX" machine get "$MACHINE_B" --json

step "3. method outside the token"
show "$VX" machine remove "$MACHINE_A" --json

step "4. bidirectional stream executes for real"
show "$VX" machine exec --no-terminal "$MACHINE_A" -- sh -c 'echo hello-from-$(hostname); id'

step "5. tampered token rejected, the real one still works"
TOK=$VIRTAX_API_KEY
LAST=${TOK: -1}
[ "$LAST" = "A" ] && LAST=B || LAST=A
export VIRTAX_API_KEY="${TOK%?}$LAST"
show "$VX" machine get "$MACHINE_A" --json
export VIRTAX_API_KEY="$TOK"
show "$VX" machine get "$MACHINE_A" --json

step "6. revoke over the admin socket"
JTI=$("$VXKEY" verify -pubkey "$PUBKEY" "$TOK" | sed -n 's/.*"jti": *"\([^"]*\)".*/\1/p' | head -1)
show "$VXKEY" revoke --admin-sock "$ADMIN_SOCK" "$JTI"
show "$VX" machine get "$MACHINE_A" --json
echo "restart the gateway with the same --revoke-file and repeat the call to prove persistence"

step "7. audit decisions"
if [ -n "${AUDIT:-}" ] && [ -r "$AUDIT" ]; then
  tail -20 "$AUDIT"
else
  echo "skipped: set AUDIT=<gateway audit log>"
fi
