#!/usr/bin/env bash
# Before/after demonstration: the same calls, first with the raw cluster key,
# then with a scoped vxkey token.
#
# Run on a host that can reach both the control API and the gateway.
# DESTRUCTIVE: the "before" block removes $MACHINE_C to show what a stolen key
# can do. Point it at a throwaway machine.
#
# Requires:
#   VIRTAX_API_DIRECT   hostname of the control API itself (e.g. vxctl.test)
#   VIRTAX_API          hostname of the vxkey gateway (e.g. vxkey.test)
#   VIRTAX_API_KEY      vxkey token (scope: Machine/Get + Inside/Exec on $MACHINE_A)
#   MACHINE_A           inside the token's scope
#   MACHINE_B           outside it
#   MACHINE_C           outside it, throwaway; it gets removed in the before block
# Optional:
#   OPERATOR_KEY_CMD    command that prints the cluster key, e.g. 'sudo -n cat .virtax-state/api-key'
#                       (keeps the key out of argv; OPERATOR_KEY also works)
#   VX=                 path to the vx CLI (default: vx)
set -uo pipefail
VX=${VX:-vx}
TOKEN=${VIRTAX_API_KEY:-}
API_GW=${VIRTAX_API:-}

if [ -n "${OPERATOR_KEY_CMD:-}" ]; then OPERATOR_KEY=$(eval "$OPERATOR_KEY_CMD"); fi

step() { printf '\n### %s\n' "$1"; }
show() { printf '$ %s\n' "$*"; "$@" 2>&1; printf '(exit %s)\n' "$?"; }

direct() {
  export VIRTAX_API=$VIRTAX_API_DIRECT VIRTAX_API_KEY=$OPERATOR_KEY
  show "$@"
}
scoped() {
  export VIRTAX_API=$API_GW VIRTAX_API_KEY=$TOKEN
  show "$@"
}

step "BEFORE: vx talks to the control API with the cluster key"
echo "client -> control API   (no gateway, no scope)"
direct "$VX" node list
direct "$VX" machine get "$MACHINE_B"
direct "$VX" machine exec --no-terminal "$MACHINE_B" -- sh -c 'hostname; id'
direct "$VX" machine stop "$MACHINE_C"
direct "$VX" machine wait "$MACHINE_C" stopped
direct "$VX" machine remove "$MACHINE_C"

step "AFTER: the same client, the same calls, but through vxkey with a scoped token"
echo "client -> vxkey -> control API   (cluster key stays inside vxkey)"
scoped "$VX" machine get "$MACHINE_A"
scoped "$VX" machine get "$MACHINE_B"
scoped "$VX" machine exec --no-terminal "$MACHINE_B" -- sh -c 'hostname; id'
scoped "$VX" machine stop "$MACHINE_C"
scoped "$VX" machine remove "$MACHINE_C"
scoped "$VX" node list
scoped "$VX" machine exec --no-terminal "$MACHINE_A" -- sh -c 'hostname; id'
