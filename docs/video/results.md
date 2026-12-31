# vxkey E2E demo — expected vs actual

Source: live Virtax host `pure-pond`, control API `10.54.174.91:7400`, Virtax 0.1.27; client `vx` 0.1.27; code at `~/vxkey`.

| Step | Expected | Actual |
|---|---|---|
| 1. Environment | Print date, kernel, commit, live nodes | `2026-12-31` UTC; `6.18.0-boxd7`; commit `6497675`; `ctl-0`, `ingress-0`, `worker-0` listed |
| 2. Quality gates | `go test -race ./...`, `go vet ./...`, `go build ./...` pass | All three exit 0; race tests passed (`internal/proxy`, `internal/token`) |
| 3. Gateway/token | Start vxkey; mint 10m token for demo-a `Machine/Get` + `Inside/Exec`; client uses gateway/token | Gateway bound `127.0.0.1:7400`; claims verified: 600s TTL, two methods, only demo-a; root key loaded by a `Hide` command and never printed |
| 4. Allowed stream | Exec demo-a; five one-second timestamps | `Inside/Exec` allowed, five timestamps printed at one-second intervals, exit 0 |
| 5. Object denial | Exec demo-b → `object_not_allowed` | `error: object_not_allowed`; client exit 125; audit decision `deny`, reason `object_not_allowed` |
| 6. Method denial | stop, remove, node list → `method_not_allowed`; demo-a still alive | Each blocked with `error: method_not_allowed`, exit 6. `hostname` on demo-a returned `demo-a`, exit 0 |
| 7. Live revoke | Left pane runs longer Exec; right pane revokes; new RPC denied; existing stream completes | Two tmux panes visible. Right pane: revoke succeeded; new Get → `token revoked`, exit 6. Left pane printed timestamps through the 14-second run and `stream-exit=0`; existing stream completed successfully |
| 8. Restart persistence | Restart gateway on same revoke file; same token still denied | PID changed `57805` → `58175`; next Get returned `token revoked`, exit 6. Audit contains `revoked` decisions after restart |

## Artifacts

- `demo.mp4`: 113.24 seconds, 1920×1080, VHS/charmbracelet capture (live run).
- `demo.tape`: VHS commands used for the recording.
- `demo.sh`: preparation, live recording, and checks.
- `demo.log`: recorder output, with the hidden restart command replaced by a redacted label.
- The original MP4 is copied byte-for-byte from the live VHS run. The displayed tape and shell script are sanitized reproductions of the actual run; the tape contains only safe command text, while the shell script documents the host-side preparation. `demo.log` preserves VHS output but redacts the hidden root-key bootstrap/restart command lines.

## Secret and frame review

- Root API key was loaded inside VHS `Hide` blocks from `/tmp/vxkey/.virtax-state/api-key`; the visible client shell received only the scoped token.
- Mint wrote the token to `/tmp/gw/token` (mode 0600) with stdout redirected. Token value is not rendered; visible `jti` is an identifier, not bearer credential.
- Raw VHS run log initially contained the literal hidden command text that reads the root key. Committed `demo.log` replaces those hidden command lines with redacted labels. It retains VHS timing/progress output and is not a byte-for-byte raw log.
- The copied MP4 is byte-identical to the live VHS output. Extracted 1920×1080 frames were reviewed at environment, scope, deny, two-pane revoke/stream, and restart points. No root key or token value is visible. Machine IDs and token `jti` are visible operational identifiers.
- VHS tape and shell are sanitized reproductions, not the exact recorder inputs used for the MP4; they document the run without embedding hidden root-key bootstrap commands. Video itself came from live execution, not prior-log playback or fabricated terminal output.
- Secret-pattern scans cover committed text artifacts. Do not commit raw host `/tmp/gw` files or raw, unredacted recorder logs.

