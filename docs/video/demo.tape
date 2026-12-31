# Live E2E capture from the real Virtax host; no log playback or mock output.
Output demo.mp4
Set Width 1920
Set Height 1080
Set FontSize 22
Set FontFamily "JetBrains Mono"
Set Padding 0
Set TypingSpeed 11ms
Require vhs
Require tmux
Require jq

Hide
Type "PS1='vxkey-demo $ '; export A=mch_922184f05b8899b06d9b B=mch_1f0f9e8e0c763b0486c8 VX=/tmp/vx; rootvx() { sudo -n env VIRTAX_API=vxctl.test VIRTAX_API_KEY=$(sudo -n cat /tmp/vxkey/.virtax-state/api-key) /tmp/vx $@; }; clear"
Enter
Sleep 600ms
Show

Type "# vxkey E2E demo on a real Virtax 0.1.27 cluster: each step states what is tested and the expected outcome"
Enter
Sleep 3s

Type "# Step 1: check real environment - expect date, kernel, repo commit and live cluster nodes"
Enter
Sleep 700ms
Type "date -u; uname -r; git -C ~/vxkey rev-parse --short HEAD"
Enter
Sleep 2.6s
Type "rootvx node list"
Enter
Sleep 3.2s

Type "# Step 2: run repo gates - expect go test -race, go vet and go build to pass"
Enter
Sleep 700ms
Type "cd ~/vxkey && go test -race ./... && go vet ./... && go build ./..."
Enter
Sleep 5s

Hide
Type "sudo -n sh -c 'VXKEY_UPSTREAM_KEY=$(cat /tmp/vxkey/.virtax-state/api-key) setsid /tmp/gw/vxkey serve --upstream 10.54.174.91:7400 --listen 127.0.0.1:7400 --pubkey /tmp/gw/public.key --audit-log /tmp/gw/audit.jsonl --revoke-file /tmp/gw/revoked.json --admin-sock /tmp/gw/admin.sock >>/tmp/gw/serve.log 2>&1 &'"
Enter
Sleep 1.2s
Type "clear"
Enter
Sleep 400ms
Show 
Type "# Step 3: gateway started hidden; mint a 10m token for demo-a Get+Exec, then point client at vxkey"
Enter
Sleep 700ms
Type "pgrep -a vxkey"
Enter
Sleep 2.6s
Type "/tmp/gw/vxkey mint --key /tmp/gw/private.key --method /virtax.control.machine.Machine/Get --method /virtax.control.inside.Inside/Exec --machine $A --ttl 10m --sub demo-cli --out /tmp/gw/token >/dev/null"
Enter
Sleep 2s
Type "/tmp/gw/vxkey verify --pubkey /tmp/gw/public.key $(cat /tmp/gw/token)"
Enter
Sleep 3.2s
Type "export JTI=$(/tmp/gw/vxkey verify --pubkey /tmp/gw/public.key $(cat /tmp/gw/token) | jq -r .jti); export VIRTAX_API=vxkey.test VIRTAX_API_KEY=$(cat /tmp/gw/token)"
Enter
Sleep 2.8s

Type "# Step 4: test allowed streaming Exec in demo-a; expect one timestamp each second for 5s"
Enter
Sleep 700ms
Type "$VX machine exec --no-terminal $A -- sh -c 'for i in 1 2 3 4 5; do date +%T; sleep 1; done'"
Enter
Sleep 7s

Type "# Step 5: test out-of-scope Exec on demo-b; expect object_not_allowed and nonzero exit"
Enter
Sleep 700ms
Type "$VX machine exec --no-terminal $B -- id; echo exit=$?"
Enter
Sleep 2.6s

Type "# Step 6: test stop/remove/node list; expect method_not_allowed and demo-a still alive"
Enter
Sleep 700ms
Type "$VX machine stop $B; echo exit=$?"
Enter
Sleep 2.4s
Type "$VX machine remove $B; echo exit=$?"
Enter
Sleep 2.4s
Type "$VX node list; echo exit=$?"
Enter
Sleep 2.4s
Type "$VX machine exec --no-terminal $A -- hostname; echo exit=$?"
Enter
Sleep 2.8s

Type "# Step 7: left pane streams for 14s; right pane revokes token; new RPC denied; stream-exit confirms original RPC finishes"
Enter
Sleep 700ms
Type "tmux kill-server 2>/dev/null || true; tmux new-session -d -s demo -x 100 -y 36 'sleep 2; bash /tmp/gw/stream.sh; sleep 20' && tmux split-window -h -t demo && tmux select-layout -t demo even-horizontal && tmux attach -t demo"
Enter
Sleep 3.0s
Type "sudo -n /tmp/gw/vxkey revoke --admin-sock /tmp/gw/admin.sock $JTI"
Enter
Sleep 2.0s
Type "$VX machine get $A; echo exit=$?"
Enter
Sleep 15s
Type "echo left stream ended"
Enter
Sleep 1s
Type "tmux detach"
Enter
Sleep 1.6s

Type "# Step 8: restart vxkey with same revoke file; expect same token still denied"
Enter
Sleep 700ms
Type "OLD=$(pgrep -x vxkey); echo old=$OLD"
Enter
Sleep 1.6s
Hide
Type "sudo -n pkill -x vxkey; sleep 0.6; sudo -n sh -c 'VXKEY_UPSTREAM_KEY=$(cat /tmp/vxkey/.virtax-state/api-key) setsid /tmp/gw/vxkey serve --upstream 10.54.174.91:7400 --listen 127.0.0.1:7400 --pubkey /tmp/gw/public.key --audit-log /tmp/gw/audit.jsonl --revoke-file /tmp/gw/revoked.json --admin-sock /tmp/gw/admin.sock >>/tmp/gw/serve.log 2>&1 &'"
Enter
Sleep 1.6s
Type "clear"
Enter
Sleep 400ms
Show
Type "echo old=$OLD new=$(pgrep -x vxkey)"
Enter
Sleep 2s
Type "$VX machine get $A; echo exit=$?"
Enter
Sleep 2.8s

Type "# Audit tail confirms allow, object_not_allowed, method_not_allowed and revoked decisions"
Enter
Sleep 700ms
Type "sudo -n jq -r '[.ts[11:19],.decision,.reason,.method]|@tsv' /tmp/gw/audit.jsonl | tail -8"
Enter
Sleep 5s
