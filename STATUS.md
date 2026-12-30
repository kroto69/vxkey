# Status

Unit and gateway tests pass (`go test`, `-race`, `go vet`).

The gateway has been run end to end against a real virtax 0.1.27 cluster with the
real `vx` 0.1.27 client: allowed `Machine/Get`, object denial, method denial, a
real `Inside/Exec` stream, tampered-token rejection, live revoke, revoke across a
gateway restart, and the audit lines for each.

Full record, commands and verbatim output: [docs/E2E.md](docs/E2E.md).
Raw transcripts and cluster snapshots: `docs/e2e/`.
Re-run: `scripts/e2e-real.sh` (see its header for the environment it needs).

Client contract measured on `vx` 0.1.27: it dials port 7400 only and treats
`VIRTAX_API` as a hostname, and it calls `/virtax.control.cluster.Cluster/Leadership`
before most commands, which a scoped token denies harmlessly.

Not covered: TLS listener, multi-node clusters, SDK clients other than `vx`,
interrupting an already-open stream by revoking mid-stream.
