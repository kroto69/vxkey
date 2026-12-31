#!/usr/bin/env bash
# Run on authorized Virtax host pure-pond. Needs VHS, tmux, jq, ffmpeg, ffprobe, Go.
# Rerun resets vxkey audit/revoke state and revokes a new demo token; it does not
# remove or modify VM disks/resources. Never enable `set -x` (root key is loaded).
set -euo pipefail
cd "$(dirname "$0")"
exec > >(tee "$PWD/demo.log") 2>&1
A=mch_922184f05b8899b06d9b
B=mch_1f0f9e8e0c763b0486c8
VX=/tmp/vx
GW=/tmp/gw
sudo -n pkill -x vxkey 2>/dev/null || true
sleep 0.5
rm -f "$GW/audit.jsonl" "$GW/revoked.json" "$GW/token" "$GW/serve.log" "$GW/admin.sock" demo.mp4

echo "[prep] ensure only demo-a and demo-b are running"
export VIRTAX_API=vxctl.test
export VIRTAX_API_KEY="$(sudo -n cat /tmp/vxkey/.virtax-state/api-key)"
for m in "$A" "$B"; do
  phase=$("$VX" machine get "$m" --json 2>/dev/null | jq -r .phase)
  if [ "$phase" != running ]; then "$VX" machine start "$m" >/dev/null 2>&1 || true; "$VX" machine wait "$m" running >/dev/null 2>&1; fi
done
unset VIRTAX_API VIRTAX_API_KEY
# Remove stale tmux state before VHS enters the split-pane test.
tmux kill-server 2>/dev/null || true
cat > "$GW/stream.sh" <<'EOF'
#!/usr/bin/env bash
/tmp/vx machine exec --no-terminal "$A" -- sh -c 'i=1; while [ "$i" -le 14 ]; do date +%T; sleep 1; i=$((i+1)); done'
rc=$?
printf 'stream-exit=%s\n' "$rc"
EOF
chmod 700 "$GW/stream.sh"

# Keep the tape self-contained; its comment must match actual stream marker.
sed -i 's/pane right revokes token; new RPC denied; original stream completes/right pane revokes token; new RPC denied; stream-exit confirms original RPC finishes/' demo.tape

(cd ~/vxkey && go test -race ./... >/dev/null && go vet ./... && go build ./...)
[ -x "$GW/vxkey" ] || (cd ~/vxkey && go build -o "$GW/vxkey" ./cmd/vxkey)
[ -f "$GW/public.key" ] || "$GW/vxkey" keygen --out-dir "$GW" >/dev/null

echo "[record] vhs demo.tape"
vhs demo.tape
duration=$(ffprobe -v error -show_entries format=duration -of csv=p=0 demo.mp4)
dims=$(ffprobe -v error -select_streams v:0 -show_entries stream=width,height -of csv=p=0 demo.mp4)
[ "$dims" = "1920,1080" ]
echo "[check] duration=${duration}s dimensions=$dims size=$(stat -c %s demo.mp4)"
awk -v d="$duration" 'BEGIN { if (d < 110 || d > 130) exit 1 }'

echo "[check] secret scan (root-key patterns and full bearer token only)"
if grep -nE 'vxk_[0-9a-f]{8,}|eyJ[A-Za-z0-9_-]{15,}\.[A-Za-z0-9_-]{15,}|Bearer [A-Za-z0-9._-]{20,}' demo.tape demo.sh demo.log 2>/dev/null; then
  echo "FAIL secret-looking string in text artifact"; exit 1
else
  echo "PASS no root key or full token in text artifacts"
fi
echo "[evidence] audit reasons"
sudo -n jq -r '.reason' "$GW/audit.jsonl" | sort | uniq -c
echo "[evidence] target checks"
sudo -n jq -c 'select(.target=="mch_922184f05b8899b06d9b" or .target=="mch_1f0f9e8e0c763b0486c8") | {method,target,decision,reason}' "$GW/audit.jsonl"
echo "[done] $(date -u)"
