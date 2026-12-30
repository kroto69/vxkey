# Verification status

Verified in this environment on 2026-12-31:

- `go test -count=1 ./...`, `go test -race ./...`, `go vet ./...` pass.
- `make build` produces `vxkey`.
- A TLS `vx` CLI smoke run reached the proxy and fake gRPC upstream. `Machine/Get` for an allowed object succeeded; another object returned `object_not_allowed`; `Machine/Remove`, `Disk/Copy`, and `Secret/Get` returned `method_not_allowed`. Audit JSONL recorded each decision. Fake upstream confirmed only allowed calls arrived and auth changed to the root key.
- `Inside/Exec` first frame decoded and passed the policy. The fake upstream received the call, but the CLI command timed out because fake upstream does not implement the Exec response protocol. This does not prove a real virtax Exec works.

Not verified: real virtax node, actual successful machine execution, revoke against a token already in a running real deployment, and every client/SDK preflight behavior. Host has no `/dev/kvm`. Real cluster acceptance requires a separate Virtax host.
