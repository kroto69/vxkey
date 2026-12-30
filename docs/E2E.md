# End-to-end record: real virtax cluster

Everything below is copied from a run against a real single-node virtax 0.1.27
install, not a fixture. Raw transcripts are in `docs/e2e/`.

- `docs/e2e/e2e2.log` — full run of [`scripts/e2e-real.sh`](../scripts/e2e-real.sh)
- `docs/e2e/e2e-restart.log` — revoked token after a gateway restart
- `docs/e2e/versions.txt`, `docs/e2e/nodes.json`, `docs/e2e/machines.json`
- `docs/e2e/revoked-read.json` — persisted revocation set

## Environment

| | |
|---|---|
| Host | Ubuntu 24.04.5, 2 vCPU / 8 GiB, kernel `6.18.0-boxd7` (`virtax_host` module loaded) |
| Cluster | virtax 0.1.27, `virtax-install up` single node: `ctl-0`, `worker-0`, `ingress-0` |
| Control API | `10.54.174.91:7400` (plaintext inside the host) |
| Client | `vx 0.1.27`, built from `8b14ca6b60289398feee5ab58a68d2617f6577f2` |
| Gateway | `vxkey` listening `127.0.0.1:7400`, upstream `10.54.174.91:7400` |
| Machines | `demo-a` = `mch_922184f05b8899b06d9b` (10.64.0.2), `demo-b` = `mch_1f0f9e8e0c763b0486c8` (10.64.0.3) |

Token scope: `Machine/Get` and `Inside/Exec`, objects = `demo-a` only, TTL 60m,
`sub` = `e2e-record`.

```
$ cat docs/e2e/versions.txt
virtax-install: 0.1.27
vx 0.1.27, built from 8b14ca6b60289398feee5ab58a68d2617f6577f2.
6.18.0-boxd7
```

## How the run was made

```bash
# on the virtax host
cd /tmp/vxkey
./vxkey mint -key /tmp/vxkey-demo-keys/private.key \
  -method /virtax.control.machine.Machine/Get \
  -method /virtax.control.inside.Inside/Exec \
  -machine mch_922184f05b8899b06d9b -ttl 60m -sub e2e-record \
  -out /tmp/gw/token-e2e

sudo -n env VIRTAX_API=vxkey.test \
  VIRTAX_API_KEY="$(cat /tmp/gw/token-e2e)" \
  MACHINE_A=mch_922184f05b8899b06d9b MACHINE_B=mch_1f0f9e8e0c763b0486c8 \
  VX=/tmp/vx VXKEY=/tmp/vxkey/vxkey PUBKEY=/tmp/vxkey-demo-keys/public.key \
  AUDIT=/tmp/gw/audit.jsonl ADMIN_SOCK=/tmp/gw/admin.sock \
  bash scripts/e2e-real.sh | tee /tmp/gw/e2e2.log
```

`/etc/hosts` maps `vxkey.test` to `127.0.0.1`, because `vx` dials a DNS name and
always port 7400 (see below).

## Results

### Unscoped call is denied

```
$ vx node list --json
{"failure":"forbidden","reason":"method_not_allowed"}
(exit 6)
```

### 1. Allowed call returns real backend data

```
$ vx machine get mch_922184f05b8899b06d9b --json
{
  "id": "mch_922184f05b8899b06d9b",
  ...
  "name": "demo-a",
  "on": "worker-0",
  "phase": "running",
  "shape": { "cpus": 1, "kind": "oci", "memory": 1073741824, ... }
}
(exit 0)
```

### 2. Same method, object outside the token

```
$ vx machine get mch_1f0f9e8e0c763b0486c8 --json
{"failure":"forbidden","reason":"object_not_allowed"}
(exit 6)
```

### 3. Method outside the token

```
$ vx machine remove mch_922184f05b8899b06d9b --json
{"failure":"forbidden","reason":"method_not_allowed"}
(exit 6)
```

### 4. Bidirectional stream executes for real

```
$ vx machine exec --no-terminal mch_922184f05b8899b06d9b -- sh -c 'echo hello-from-$(hostname); id'
hello-from-demo-a
uid=0(root) gid=0(root) groups=0(root),10(wheel)
(exit 0)
```

The output comes from inside the VM: the stream was proxied, not answered by
the gateway.

### 5. Tampered token rejected, the real one still works

```
$ vx machine get mch_922184f05b8899b06d9b --json     # last byte changed
{"failure":"forbidden","reason":"invalid token"}
(exit 6)
$ vx machine get mch_922184f05b8899b06d9b --json     # unmodified token
{ "id": "mch_922184f05b8899b06d9b", ... }
(exit 0)
```

### 6. Revoke over the admin socket

```
$ vxkey revoke --admin-sock /tmp/gw/admin.sock tok_6382bd1dfc370e0c076791e6f529474d
revoked tok_6382bd1dfc370e0c076791e6f529474d
(exit 0)
$ vx machine get mch_922184f05b8899b06d9b --json
{"failure":"forbidden","reason":"token revoked"}
(exit 6)
```

And after restarting the gateway with the same `--revoke-file`
(`docs/e2e/e2e-restart.log`):

```
$ vx machine get mch_922184f05b8899b06d9b --json   # token revoked before the restart
{"failure":"forbidden","reason":"token revoked"}
(exit 6)
```

### 7. Audit trail

Every decision above appears in the JSONL log, including the denied preflight
calls the CLI makes on its own:

```json
{"ts":"2026-12-30T22:31:21.184409915Z","jti":"tok_6382bd1dfc370e0c076791e6f529474d","sub":"e2e-record","method":"/virtax.control.inside.Inside/Exec","target":"mch_922184f05b8899b06d9b","decision":"allow","reason":"allowed"}
{"ts":"2026-12-30T22:31:21.193323002Z","method":"/virtax.control.machine.Machine/Get","decision":"deny","reason":"invalid_token"}
{"ts":"2026-12-30T22:31:21.20768681Z","jti":"tok_6382bd1dfc370e0c076791e6f529474d","sub":"e2e-record","method":"/virtax.control.machine.Machine/Get","decision":"deny","reason":"revoked"}
```

`Cluster/Leadership` is denied on nearly every call; `vx` sends it first and
continues without it. That is the expected deny-by-default behaviour, not an
error, and it is why the log shows repeated `method_not_allowed` lines between
the interesting ones.

## Client contract findings (vx 0.1.27)

- `vx` dials **port 7400**, hardcoded, and does not accept `host:port` in
  `VIRTAX_API`. The value is resolved as a hostname; the gateway must therefore
  listen on 7400 of an address that name resolves to.
- Plaintext HTTP/2 on 7400 works: this run used `VIRTAX_API=vxkey.test` with no
  TLS. A TLS-terminated deployment was not exercised here; if you terminate TLS,
  verify it with `vx` before relying on it.
- `vx` calls `/virtax.control.cluster.Cluster/Leadership` before most commands.
  A token without it still works for the allowed calls.

## Local checks

```
$ go test -count=1 ./...   -> ok vxkey/internal/proxy, ok vxkey/internal/token
$ go test -race -count=1 ./...
$ go vet ./...             -> clean
```

`cmd/vxkey` and `internal/audit` have no unit tests of their own; the proxy and
token packages carry the gateway's behaviour tests, and this document is the
real-cluster check on top of them.

## Not proven here

- Token theft replay before `exp` is possible by design; short TTL + revoke.
- Revocation does not interrupt an already-open stream, only new RPCs.
- TLS listener, multi-node clusters, and SDK clients other than `vx`.
