# End-to-end record: real virtax cluster

Everything below is copied from a run against a real single-node virtax 0.1.27
install, not a fixture. Raw transcripts are in `docs/e2e/`.

- `docs/e2e/before-after.log` — the same calls with the raw cluster key, then with a token
- `docs/e2e/e2e2.log` — full run of [`scripts/e2e-real.sh`](../scripts/e2e-real.sh)
- `docs/e2e/e2e-restart.log` — revoked token after a gateway restart
- `docs/e2e/versions.txt`, `docs/e2e/nodes.json`, `docs/e2e/machines.json`
- `docs/e2e/revoked-read.json` — sanitized evidence copy, not the runtime file; `docs/e2e/README.md` explains its mode and what it proves.

## Where vxkey sits

A virtax API key grants every caller the same power. vxkey adds one hop so the
cluster key is held by exactly one process, and callers hold something smaller.

```text
BEFORE
  vx / SDK / CI / agent ──── Bearer <cluster key> ─────────────▶ control API :7400
                             (one key: every method, every machine)

AFTER
  vx / SDK / CI / agent ──── Bearer <vxkey token> ──▶ vxkey ──── Bearer <cluster key> ──▶ control API :7400
                                                      │  holds the only copy of the key
                                                      ├─ verify Ed25519 signature, exp, jti revocation
                                                      ├─ method allowlist        (deny by default)
                                                      ├─ object ID from the first protobuf frame
                                                      └─ one JSONL audit line per decision
```

| | holds |
|---|---|
| caller (vx, SDK, CI, agent) | a token: TTL, allowed methods, allowed object IDs |
| vxkey | the cluster key (from `VXKEY_UPSTREAM_KEY`), the signing public key |
| control API | nothing new — it still sees one caller, the gateway |

What the client changes: `VIRTAX_API` (hostname of vxkey) and `VIRTAX_API_KEY`
(the token). Commands, flags, output and SDK code stay identical. The token
cannot be widened without the signing key, cannot outlive `--ttl`, and can be cut
off mid-life with `vxkey revoke`. The cluster key is never written to the audit
log and never returned in an error.

## Before / after: same client, same calls

Run with [`scripts/before-after.sh`](../scripts/before-after.sh) on the cluster
host. `demo-a` is the machine the token scopes to, `demo-b` is any other
machine, `demo-c` is a throwaway used to show what a stolen key can destroy.

BEFORE — `vx` talks to the control API directly with the cluster key:

```
$ vx node list
NAME       KIND     ARCHITECTURE  ADDRESS         MEMBERSHIP  PLACEMENT  HEALTH  BUILD
ctl-0      control  x86-64        10.255.255.251                                 c4473dc9b62ba4b2
ingress-0  ingress  x86-64        10.255.255.250  serving                alive   c4473dc9b62ba4b2
worker-0   worker   x86-64        10.255.255.249  serving     included   alive   c4473dc9b62ba4b2
(exit 0)

$ vx machine get mch_1f0f9e8e0c763b0486c8          # nothing scopes this key to it
          ID: mch_1f0f9e8e0c763b0486c8
        Name: demo-b
       Phase: running
     Command: sh -c sleep 3600
(exit 0)

$ vx machine exec --no-terminal mch_1f0f9e8e0c763b0486c8 -- sh -c 'hostname; id'
demo-b
uid=0(root) gid=0(root) groups=0(root),10(wheel)
(exit 0)

$ vx machine stop mch_24798c58c9c63568fac1
Stopping machine mch_24798c58c9c63568fac1
(exit 0)
$ vx machine remove mch_24798c58c9c63568fac1
Removed the machine mch_24798c58c9c63568fac1.
Its disks stay: dsk_0d7934aebc2e46a8d4be.
(exit 0)
```

One leaked key: cluster topology, any machine's record, a root shell in any
machine, and machines deleted. `remove` needs the machine stopped first; the key
can stop it too.

AFTER — identical client, identical calls, pointed at vxkey with a token scoped
to `demo-a` for `Machine/Get` and `Inside/Exec`:

```
$ vx machine get mch_922184f05b8899b06d9b          # in scope
          ID: mch_922184f05b8899b06d9b
        Name: demo-a
       Phase: running
(exit 0)

$ vx machine get mch_1f0f9e8e0c763b0486c8
error: object_not_allowed
(exit 6)

$ vx machine exec --no-terminal mch_1f0f9e8e0c763b0486c8 -- sh -c 'hostname; id'
error: object_not_allowed
(exit 125)

$ vx machine stop mch_24798c58c9c63568fac1
error: method_not_allowed
(exit 6)
$ vx machine remove mch_24798c58c9c63568fac1
error: method_not_allowed
(exit 6)

$ vx node list
error: method_not_allowed
(exit 6)

$ vx machine exec --no-terminal mch_922184f05b8899b06d9b -- sh -c 'hostname; id'
demo-a
uid=0(root) gid=0(root) groups=0(root),10(wheel)
(exit 0)
```

The scoped Get/Exec calls return live data and execute inside the VM. Note exit codes: `vx machine exec` reports object denial as 125; unary denials report 6. The raw transcript preserves both.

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
