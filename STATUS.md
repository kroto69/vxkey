# Verification status

## Real cluster, 2026-12-31 (Virtax 0.1.27 on one server)

Host: Ubuntu 24.04.5, kernel `6.18.0-boxd7`, `virtax-install up` single-node
(control `ctl-0`, worker `worker-0`, ingress `ingress-0`). API: `10.54.174.91:7400`.

Verified end to end against that cluster, with the real `vx` 0.1.27 CLI:

- `go test -count=1 ./...`, `go test -race ./...`, `go vet ./...` pass; `make build` works.
- `vx machine get mch_922184f05b8899b06d9b` through `vxkey` returned the live
  machine record (token allowed `Machine/Get` + `Inside/Exec` for that machine).
- `vx machine get mch_1f0f9e8e0c763b0486c8` -> `forbidden: object_not_allowed`.
- `vx machine remove <allowed machine>` -> `forbidden: method_not_allowed`.
- `vx machine exec --no-terminal <allowed machine> -- sh -c 'echo hello-from-A; id'`
  returned `hello-from-A` and `uid=0(root)` from inside the VM: a real
  bidirectional `Inside/Exec` stream proxied through the gateway.
- Tampered token (last character changed) -> `forbidden: invalid token`; the
  untampered token still worked.
- Revoke over the Unix admin socket -> the same token then returned
  `forbidden: token revoked`, and the revocation persisted in
  `revoked.json` and still applied after restarting the gateway.
- Audit JSONL recorded every decision (`allow`, `object_not_allowed`,
  `method_not_allowed`, `revoked`, `invalid token`).

Client note: `vx` resolves the API by DNS name and always dials port 7400, so
the gateway must listen on 7400 of an address the name resolves to. `vx` also
sends `/virtax.control.cluster.Cluster/Leadership` before most calls; that
method is denied by default and the CLI proceeds anyway.

## Earlier fake-upstream run

- TLS `vx` smoke test against a fake gRPC upstream exercised method denial,
  object denial, header/trailer propagation, streaming and audit. It proved
  enforcement only; it could not prove real Exec, which is now covered above.

## Not verified

- Proof that a stolen token cannot be replayed before `exp` (by design: it can).
- Revocation of a stream that is already open (revocation applies to new RPCs).
- Multi-cluster or SDK-specific preflight differences.
