# vxkey

**Judging? Start here: [vxkey in one page](docs/FOR-JUDGES.md) — what it does,
why it exists, and what the demo proves.**

Scoped capability gateway for the [virtax](https://virtax.dev) control API.

A virtax API key is all-or-nothing: `ApiKey` has no scope fields, and the
control API's gate accepts any unexpired key for every service. One key leaked
from a CI runner, a `.env`, or an agent sandbox can read secrets, exec into and
copy disks from every machine, and remove machines cluster-wide.

`vxkey` puts a small gRPC gateway in front of the control API. The real cluster
key stays inside the gateway. Clients get an Ed25519-signed, short-lived token
that names the exact gRPC methods and object IDs it may use. Everything else is
denied by default. The `vx` CLI and the SDKs keep sending
`authorization: Bearer <token>`; only `VIRTAX_API` changes.

```text
vx / SDK ── Bearer <vxkey-token> ──▶ vxkey ── Bearer <cluster-key> ──▶ control API
                                      │
                                      ├─ signature + expiry + revocation
                                      ├─ method allowlist (deny by default)
                                      ├─ protobuf object-ID check
                                      └─ JSONL audit decision
```

Real-cluster E2E demo (VHS, 113 s, 1920×1080):
[MP4](docs/video/demo.mp4) · [tape](docs/video/demo.tape) · [recorder](docs/video/demo.sh) · [run log](docs/video/demo.log) · [expected vs actual](docs/video/results.md).
The video records live CLI/gateway runs, including real denials, live revoke,
stream completion, and revoke persistence after gateway restart. Root API key
loads only inside VHS `Hide`; shell client uses scoped token.

Previous short terminal overview: [vxkey-demo.mp4](docs/video/vxkey-demo.mp4).
It is a rendered terminal transcript, not a second live VHS capture.

## Easy start

**What it does:** vxkey is a gate between your tools and Virtax. The real
cluster key stays on the gate. Everyone else gets a token that can only touch
the machines you choose.

**Why use it:** a leaked token no longer opens the whole cluster, every action
is logged, a token can be revoked without changing the cluster key, and the
client only changes two environment variables.

Two sides, one small step each.

### Side A — gateway machine (can reach the Virtax control API)

```bash
curl -fsSL https://raw.githubusercontent.com/kroto69/vxkey/master/scripts/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
vxkey-up
```

`vxkey-up` asks four simple things and handles the rest:

1. Virtax API address — used automatically from `VIRTAX_API` when set.
2. Cluster API key — typed hidden, saved `0600`, never passed in argv.
3. Machines to allow — pick from the live machine list; choose one or
   several (`1,2`, IDs, or `all`).
4. Address clients use — Enter for same machine only, or a host/IP.

It then starts the gateway on port 7400 and writes
`~/.config/vxkey/client.sh` for the client machine. Run `vxkey-up` again to
refresh the token without retyping anything; `vxkey-up stop` stops the gateway.

With several VMs, one token can cover exactly the machines you picked: `Get`
and `Exec` work on those and still fail with `object_not_allowed` on the rest.
Change the allowed set later without prompts:

```bash
VXKEY_MACHINE="mch_alpha,mch_beta" vxkey-up   # or "all" from the live list
```

New machines created later are not added automatically; rerun `vxkey-up` after
creating one. For a different token per client, mint separate tokens with
`vxkey mint` (see below).

### Side B — client machine (already has the normal `vx` CLI)

Copy the one file over, source it, use `vx` as usual:

```bash
scp gateway-host:~/.config/vxkey/client.sh ~/vxkey-client.sh
source ~/vxkey-client.sh
vx machine get mch_yourmachine
```

`client.sh` is just two exports:

```bash
export VIRTAX_API='<gateway address>'
export VIRTAX_API_KEY='<scoped token>'
```

No vxkey install is needed on the client. Everything on side A lives in
`~/.config/vxkey` (keys, token, audit log, revocation state). For TLS,
multiple machines, custom scopes, or multiple tokens, see [Run](#run) and
[Key and token management](#key-and-token-management).

## Before / after

```text
BEFORE   vx / SDK / CI / agent ── Bearer <cluster key> ──────────▶ control API
         one key: every method, every machine, no audit, no expiry by default

AFTER    vx / SDK / CI / agent ── Bearer <vxkey token> ──▶ vxkey ── Bearer <cluster key> ──▶ control API
                                                          holds the only copy of the key,
                                                          checks signature / TTL / method / object,
                                                          writes one audit line per decision
```

The client changes two environment variables and nothing else. Measured on a
real cluster, same client and same commands: with the cluster key `vx node list`,
`vx machine get <other>`, and `vx machine exec <other>` succeed. A separate
throwaway machine is stopped and removed. Through vxkey with a token scoped to
one other machine, node listing and stop/remove return `method_not_allowed`,
and calls on the out-of-scope machine return `object_not_allowed`. Scoped Get
and Exec still work. Full transcript and limits: [docs/E2E.md](docs/E2E.md).

## Why this matters

The other things people build on virtax run workloads — fork a database, migrate
a live server, scale a machine, give a class of students their own VM. Every one
of those becomes a credential-spreading problem the moment CI, a bot, or an agent
drives it: the only credential virtax ships is a cluster-wide key that reads
secrets, execs into any machine and deletes machines, with no scope, no audit
and no expiry unless one is set. vxkey is the missing boundary for that
automation: one gateway holds the cluster key, callers get a short-lived token
naming the methods and machines they may touch, everything else is denied by
default, every decision is logged, and a leaked token can be revoked.

## Under the hood

- Raw gRPC with `grpc.UnknownServiceHandler` and a pass-through codec: no
  generated stubs, so any virtax method can be proxied, and unknown methods are
  denied by policy instead of failing open.
- Only the first request frame is decoded, with a small protobuf wire reader,
  for the methods that need an object check (`Machine/Get`, `Machine/Remove`,
  `Inside/Exec` → `ExecRequest.start.machine` at path `1.1`, `Disk/Copy`,
  `Secret/Get` → nested `SecretRef.store/name`). After that frame the stream is
  forwarded without buffering, headers/trailers/status preserved, cancellation
  propagated.
- Two independent deny layers, with distinct reasons in responses and the audit
  log: `method_not_allowed` (method not in the token) and `object_not_allowed`
  (method allowed, object outside scope). Bad signature/expiry → `invalid token`,
  revoked jti → `token revoked`.
- Tokens are Ed25519-signed `<payload>.<signature>`, held as bearer credentials
  with an expiry; revocation lives in a `0600` file rewritten atomically and is
  served over a local Unix socket only.

## What was built during the hackathon

All of `vxkey` (CLI, token/revoke store, gateway, policy, protobuf extraction,
audit, tests, the real-cluster E2E record) was written during the hackathon.
virtax itself is unmodified and used as published (0.1.27).

## What it does

- Verifies a compact `<payload>.<signature>` token with Ed25519.
- Enforces a per-token method allowlist. A method not in the token never
  reaches the upstream.
- Decodes the first protobuf request frame and checks the resource ID against
  the token: machine for `Machine/Get`, `Machine/Remove` and `Inside/Exec`,
  disk for `Disk/Copy`, and `store/name` for `Secret/Get`.
- Proxies unary, client-streaming, server-streaming and bidirectional streams
  without buffering after the first frame, preserving headers, trailers and
  gRPC status, and propagating cancellation.
- Supports live revocation over a local Unix socket. Revocation is persisted
  with an atomic write and mode `0600`.
- Writes one JSON decision per request to a JSONL audit log.
- Never logs, returns or writes the upstream cluster key.

## The gap this closes

From the upstream source at `main` (checked 30 December 2026):

- `cluster/proto/virtax/cluster/access.proto`: `ApiKey` has only
  `id, of, made, expires, used, name, labels, tags`. No scope or role.
- `control/api/proto/virtax/control/access.proto`: `CreateKeyRequest` has only
  `expires` and `described`.
- `control/bin/src/gate.rs`: any matching, unexpired key becomes
  `Caller { person, With::Key(id) }`. Resource services only require a proven
  caller; they do not consult the key ID.
- `control/bin/src/machine.rs`: `Machine/Remove` is `Given` + `propose`, with no
  owner or label check. `Secret/Get` likewise has no per-key rule.

Two corrections to common assumptions:

- An API key **cannot mint another key**: `Access/CreateKey` requires a
  person/session (`person_caller` rejects `With::Key`). A stolen key is still
  full read/exec/delete/secrets within the cluster.
- `expires` is optional; a key without it does not expire.

`vxkey` does not patch virtax. It enforces the missing boundary outside the
control API while keeping the client contract identical.

## gRPC method and extraction map

| Full method | Kind | First-frame target |
|---|---|---|
| `/virtax.control.machine.Machine/Get` | unary | field `1` string `machine` |
| `/virtax.control.machine.Machine/Remove` | unary | field `1` string `machine` |
| `/virtax.control.inside.Inside/Exec` | bidi stream | `ExecRequest.start` (field `1`) → `ExecStart.machine` (field `1`), path `1.1` |
| `/virtax.control.disk.Disk/Copy` | unary | field `1` string `disk` |
| `/virtax.control.secret.Secret/Get` | unary | field `1` `SecretRef` → `store` (field `1`) / `name` (field `2`), target `store/name` |

Methods not in this table can still be allowed by a token, but only the method
allowlist applies to them. Add an extraction entry before allowing a method
whose object must be constrained. Everything is deny-by-default.

## Build

Requires Go 1.23+.

```bash
go build -o vxkey ./cmd/vxkey
go test ./...
```

The tests include an end-to-end raw gRPC upstream that checks method denial,
object denial, header/trailer propagation, bidirectional streaming, upstream
status propagation, live revocation, invalid tokens and the audit log.

## Key and token management

```bash
./vxkey keygen                         # private.key (0600), public.key
./vxkey mint --key private.key \
  --method /virtax.control.machine.Machine/Get \
  --method /virtax.control.inside.Inside/Exec \
  --machine mch_alpha_01 \
  --ttl 10m --sub ci-runner-42          # prints the token
./vxkey verify TOKEN                    # prints claims
./vxkey revoke --admin-sock /tmp/vxkey.sock tok_...
```

The token payload looks like:

```json
{
  "jti": "tok_...",
  "sub": "ci-runner-42",
  "iat": 1767110400,
  "exp": 1767114000,
  "methods": [
    "/virtax.control.machine.Machine/Get",
    "/virtax.control.inside.Inside/Exec"
  ],
  "objects": {
    "machine": ["mch_alpha_01"],
    "disk": [],
    "secret": []
  }
}
```

`methods` is mandatory. An empty or missing `objects.<kind>` means no access to
that kind; an object ID not in the list is denied. A method that is mapped to an
object kind but whose request cannot be decoded is denied (`malformed_request`).

## Run

```bash
export VXKEY_UPSTREAM_KEY='the real cluster API key'   # do not put it in argv
./vxkey serve \
  --upstream control.internal:443 \
  --upstream-ca cluster-ca.pem \
  --listen 0.0.0.0:443 \
  --tls-cert fullchain.pem --tls-key key.pem \
  --pubkey public.key \
  --audit-log vxkey-audit.jsonl \
  --revoke-file vxkey-revoked.json \
  --admin-sock /tmp/vxkey.sock
```

- `--upstream` accepts `host:port` (plaintext inside a trusted network) or
  `https://host` with `--upstream-ca`. Prefer TLS to the control API.
- `vx` 0.1.27 dials **port 7400 and only port 7400**, and it treats
  `VIRTAX_API` as a hostname, not `host:port`. Run the gateway on 7400 of an
  address that name resolves to; see [docs/E2E.md](docs/E2E.md) for the measured
  behaviour. Plaintext on 7400 is what the recorded run used; a TLS terminator
  in front is possible but was not exercised, so verify it with `vx` first.
- The root key is read from `VXKEY_UPSTREAM_KEY`. `--upstream-key` exists for
  compatibility but is visible in `ps`; prefer the environment.
- `--audit-log` and `--revoke-file` are created `0600`. The admin socket is
  `0600` and local-only.

## Verified on a real cluster

`docs/E2E.md` records a run against virtax 0.1.27 (one control node, one worker,
one ingress), driven by the real `vx` 0.1.27 client, with the raw transcripts in
`docs/e2e/`: allowed `Machine/Get`, object denial, method denial, a real
`Inside/Exec` stream (`hello-from-demo-a`, `uid=0(root)`), tampered-token
rejection, live revoke, revoke surviving a gateway restart, and the audit lines
for each. Re-run it with `scripts/e2e-real.sh`.

## Demo path

1. Start a virtax node/cluster and create two machines, `mch_A` and `mch_B`.
2. Start `vxkey` as above with a DNS name and trusted TLS certificate.
3. Mint a token for `mch_A` with `Machine/Get` and `Inside/Exec`.
4. Point the client at the gateway:

   ```bash
   export VIRTAX_API=vxkey.internal      # a hostname resolving to the gateway; port 7400
   export VIRTAX_API_KEY="$TOKEN"
   vx machine get mch_A
   vx machine exec --no-terminal mch_A -- sh -c 'echo hello from A'
   ```

5. Expected denials use exact gateway reasons (not one generic status string):

   ```text
   vx machine get mch_B  -> object_not_allowed
   vx machine remove mch_A -> method_not_allowed
   ```

6. Revoke and open a **new** RPC:

   ```bash
   ./vxkey revoke --admin-sock /tmp/vxkey.sock tok_...
   vx machine get mch_A  # token revoked
   ```

   Revocation blocks new RPCs. It does not terminate a stream already open.
   Tokens are bearer credentials and can be replayed until expiry unless revoked;
   use a short TTL. See [docs/E2E.md](docs/E2E.md) for tested results and exit codes.

7. `scripts/before-after.sh` runs a destructive before/after comparison.
   `MACHINE_C` is stopped and removed in the direct-key phase. Set it to a
   disposable test machine only; never point it at a machine with data to keep.

If a real client makes a preflight call that is not in the token, the audit log
shows the method and the `method_not_allowed` reason. Add that method to the
token explicitly; do not widen the method map silently.

## Audit entry

```json
{"ts":"2026-12-31T00:00:00Z","jti":"tok_...","sub":"ci-runner-42","method":"/virtax.control.machine.Machine/Get","target":"mch_b","decision":"deny","reason":"object_not_allowed"}
```

## Security notes

- Tokens are bearer credentials. A stolen token can be replayed until `exp`;
  use short TTLs and revoke. Proof-of-possession is out of scope.
- Revocation affects new RPCs. A stream already open when revoke runs continues
  until it ends or the client cancels.
- The gateway is security-critical. A method missing from the policy table is
  still denied, because policy starts from the token method allowlist. An
  unmapped method that a token explicitly allows is method-scoped only.
- Never expose the admin socket over TCP.
- Root key and private key are read from files/env; they are never written to
  the audit log or returned to a client.
- The JWT-like payload is signed, not encrypted. Do not put secrets in it.

## Limitations / next steps

- One cluster per gateway process; multi-cluster federation is out of scope.
- No sub-token attenuation yet. Mint separate tokens instead.
- No database or web UI; revocation and audit are local files.
- The method map must be extended for new virtax releases and for any workflow
  that needs object-level restriction.
- A production version would enforce scopes in the control API itself; this
  entry demonstrates the boundary while leaving core virtax unpatched.

## Layout

```
cmd/vxkey/            CLI: keygen, mint, verify, revoke, serve
internal/token/       Ed25519 claims, signing, verification, revocation store
internal/proxy/       raw gRPC gateway, method/object policy, protobuf extraction
internal/audit/       append-only JSONL decisions
scripts/e2e-real.sh         real-cluster checks: allow, deny, stream, tamper, revoke
scripts/before-after.sh     same calls with the raw key, then with a token
docs/E2E.md           measured record, commands and output
docs/e2e/             raw transcripts and cluster snapshots
```
