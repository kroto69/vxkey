# vxkey in one page

**vxkey is a gate in front of Virtax. The cluster's master key stays at the
gate; everyone else gets a small token that only works on chosen machines.**

That is the whole idea. The rest of this page shows why it matters and how to
see it working.

## The aha moment

Virtax ships one API key. That key can read secrets, exec into any machine,
copy or delete disks, and remove machines across the whole cluster. Anyone
who has it — a CI job, a script, an AI agent, a teammate — has the master key.

vxkey turns that master key into key cards:

- **Master key** (`VIRTAX_API_KEY` today): one key, every action, every machine.
- **Key card** (a vxkey token): a few actions on a few machines, for a short time.
- **Gate** (`vxkey`): holds the only copy of the master key, checks each card,
  blocks what the card does not allow, and writes a line in the log.
- **Lost card**: revoke it in one command. The master key does not change and
  other people keep working.

The client keeps using the normal `vx` CLI. Only two environment variables
change: where it connects, and which key it presents.

## Where vxkey sits

```text
WITHOUT vxkey

  CI / agent / script / teammate
              │  master key
              ▼
      Virtax control API  ──▶  every machine, every action


WITH vxkey

  CI / agent / script / teammate
              │  small token (only Get + Exec, only these VMs)
              ▼
      ┌───────────────────────────┐
      │ vxkey  (gate)             │
      │ holds the master key      │
      │ checks scope + revocation │
      │ writes an audit line      │
      └─────────────┬─────────────┘
                    │  master key (never leaves the gate)
                    ▼
            Virtax control API
                    ▼
              worker / node
                    ▼
                your VMs
```

vxkey does not touch VMs, disks, or nodes. It only decides whether a request
may continue to the Virtax control API.

## Why use it

- **Small blast radius.** A leaked token only opens the machines and actions
  written on that token. Everything else returns a clear denial.
- **Safe delegation.** Give a CI job, an agent or a new teammate access to one
  machine without handing over the cluster key.
- **See what happened.** Every allow and deny becomes one JSON line: who, what
  method, which machine, why.
- **Instant cut-off.** Revoke a token without rotating the cluster key.
- **No fork, no lock-in.** Virtax core is unchanged; the client changes two
  environment variables. It works with the existing CLI and SDKs.

Why this matters for Virtax as a platform: each project built on top of it —
CI runners, agents, hosting panels, classrooms — sooner or later needs to give
someone limited access. vxkey gives them a shared front door instead of each
one inventing its own credential system.

## How one request flows

Example: a token was issued for machine `demo-a` with `Machine/Get` and
`Inside/Exec`.

1. Client runs `vx machine get demo-a` against vxkey.
2. vxkey checks the token signature, expiry, and whether it was revoked.
3. It checks the method is allowed by the token.
4. It reads the target machine ID out of the request and checks it is allowed.
5. Allowed: vxkey forwards the call to Virtax with the real cluster key.
6. Denied: the client gets a specific reason and nothing reaches Virtax.

The same request with other values produces named denials:

- another machine → `object_not_allowed`
- another method (stop, remove, node list) → `method_not_allowed`
- after revoke → `token revoked`

## Try it in two steps

On the machine that can reach the Virtax control API:

```bash
curl -fsSL https://raw.githubusercontent.com/kroto69/vxkey/master/scripts/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
vxkey-up
```

`vxkey-up` asks for the API address, the cluster key (hidden), which machines
to allow (pick one, several, or `all`), and where clients connect. It starts
the gateway and writes a `client.sh` with two exports.

On the client machine (only the normal `vx` CLI is needed):

```bash
scp gateway-host:~/.config/vxkey/client.sh ~/vxkey-client.sh
source ~/vxkey-client.sh
vx machine get mch_yourmachine
```

## What the demo video shows

The 113-second video is a live run against a real Virtax cluster, not a
mock-up. In order:

1. Real environment: date, kernel, commit, live node list.
2. Repository gates: `go test -race`, `go vet`, `go build`.
3. Start vxkey and issue a 10-minute token for one machine (`Get` + `Exec`).
4. Allowed: streaming `Exec` on `demo-a` returns one timestamp per second.
5. Denied: `Exec` on `demo-b` returns `object_not_allowed`.
6. Denied: stop, remove and node list return `method_not_allowed`; `demo-a`
   is still alive.
7. Live revoke: while a stream is running, another pane revokes the token.
   A new RPC is refused (`token revoked`); the already-open stream finishes
   normally.
8. Persistence: restart vxkey with the same revocation file; the same token
   is still refused.

Links: [video](video/demo.mp4) ·
[what was expected vs seen](video/results.md) ·
[recording script](video/demo.sh).

## What is real, and where the proof is

- Verified against Virtax 0.1.27 with the real `vx` 0.1.27 client, one control
  node, one worker and one ingress.
- Raw transcripts: [docs/E2E.md](E2E.md) and [docs/e2e/](e2e/).
- Before/after on the same calls: [before-after.log](e2e/before-after.log).
- Audit entries for each decision: [docs/E2E.md](E2E.md#results).
- Revocation survives restart; token tampering is rejected; allowed `Exec`
  really returns output from the machine.

## Honest limits

- Tokens are bearer credentials: anyone holding one can use it until it
  expires or is revoked. Keep TTLs short.
- Revocation blocks new RPCs. A stream already open when you revoke keeps
  running until it finishes.
- One gateway serves one cluster. TLS is supported by the server but the
  one-command setup uses plain HTTP/2 on port 7400; put TLS in front for
  untrusted networks.
- Only `Get` and `Exec` are preset in the setup helper. Other methods can be
  added explicitly with `vxkey mint`.
- vxkey does not patch Virtax core. A production version would put scopes in
  the control API itself; this entry shows the boundary without changing it.

## Where to read more

- [README](../README.md) — setup, architecture, security notes, limitations.
- [docs/E2E.md](E2E.md) — measured end-to-end run, commands and output.
- [docs/video/results.md](video/results.md) — expected vs actual for every demo step.
