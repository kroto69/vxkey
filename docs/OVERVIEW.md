# What is vxkey?

**vxkey is a gate in front of Virtax. The cluster's master key stays at the
gate; everyone else gets a small token that only works on chosen machines.**

Virtax ships one API key. That key can read secrets, exec into any machine,
copy or delete disks, and remove machines across the whole cluster. Anyone who
has it — a CI job, a script, an AI agent, a teammate — has the master key.

vxkey turns that master key into key cards:

- **Master key** (`VIRTAX_API_KEY` today): one key, every action, every machine.
- **Key card** (a vxkey token): a few actions on a few machines, for a short time.
- **Gate** (`vxkey`): holds the only copy of the master key, checks each card,
  blocks what the card does not allow, and writes a line in the log.
- **Lost card**: revoke it in one command. The master key does not change and
  other people keep working.

The client keeps using the normal `vx` CLI. Only two environment variables
change: where it connects, and which key it presents.

## 5W1H

- **What:** a scoped credential gateway in front of the Virtax control API.
  The real cluster key stays in the gateway; clients get short-lived tokens
  limited to exact methods and machines.
- **Why:** one Virtax API key can do everything, so any leaked key exposes the
  whole cluster. vxkey limits the blast radius, logs every decision, and makes
  access revocable.
- **Who:** CI/CD jobs, AI agents and automation scripts, teammates and
  contractors, and multi-user products built on Virtax.
- **Where:** between the client and the Virtax control API, on a host that can
  reach the control API (port 7400). It does not run inside VMs or modify
  Virtax.
- **When:** whenever a person or process needs only limited Virtax access, or
  when access must expire and be revocable without rotating the cluster key.
- **How:** install a prebuilt binary, run `vxkey-up` (API address, cluster key,
  allowed machines), copy the generated `client.sh` to the client, then use the
  normal `vx` CLI. The gateway checks signature, expiry, method, object and
  revocation on each call, then forwards allowed calls with the cluster key and
  writes one audit line.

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

## Common use cases

### 1. CI/CD jobs that touch one machine

A deploy job needs to run commands on the staging VM. Instead of storing the
cluster key in CI secrets, the job gets a 1-hour token for that VM with `Get`
and `Exec`. If the CI logs leak the token, prod and every other VM are still
closed. When the job ends, the token expires on its own.

### 2. AI agents and automation scripts

An agent can run commands in a sandbox VM but must not remove machines, read
secrets, or touch other machines. Give it a token scoped to that sandbox. Every
command it runs shows up in the audit log, and a bad run can be cut off with
one revoke command.

### 3. Teammates and contractors

A new teammate needs shell access to one machine for a week. They get a token
instead of the cluster key. When the work is done — or immediately, if
something looks wrong — revoke the token. Nobody has to rotate the cluster key
or interrupt everyone else.

### 4. Products and panels built on Virtax

Any tool built on Virtax that serves multiple users (hosting panels,
classrooms, demo environments, internal portals) has the same problem: it
holds the cluster key for all of its users. The tool can keep the key on its
own gateway and hand each customer a token for only their machines.

### 5. Shared demo or workshop environments

Each participant gets a token that can `Exec` only their own VM. They cannot
stop, remove, or snoop on someone else's machine even if they share a cluster.

In all of these the pattern is the same: the master key stays in one process,
and people and programs get small, expiring, revocable access.

## How one request flows

Example: a token was issued for machine `demo-a` with `Machine/Get` and
`Inside/Exec`.

1. Client runs `vx machine get demo-a` against vxkey.
2. vxkey checks the token signature, expiry, and whether it was revoked.
3. It checks the method is allowed by the token.
4. It reads the target machine ID out of the request and checks it is allowed.
5. Allowed: vxkey forwards the call to Virtax with the real cluster key.
6. Denied: the client gets a specific reason and nothing reaches Virtax.

The same setup produces named denials:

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

## What has actually been tested

- Verified against Virtax 0.1.27 with the real `vx` 0.1.27 client on a running
  cluster: allowed `Get` and streaming `Exec`, denied other machines and
  methods, revoke, tampered token, and revoke surviving a gateway restart.
- Raw transcripts: [docs/E2E.md](E2E.md) and [docs/e2e/](e2e/).
- Same calls with the raw cluster key vs a scoped token:
  [before-after.log](e2e/before-after.log).
- Live 113-second recording of the whole flow:
  [video](video/demo.mp4) ·
  [expected vs seen](video/results.md) ·
  [recording script](video/demo.sh).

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
  the control API itself; this project shows the boundary without changing it.

## Where to read more

- [README](../README.md) — setup, architecture, security notes, limitations.
- [docs/E2E.md](E2E.md) — measured end-to-end run, commands and output.
- [docs/video/results.md](video/results.md) — expected vs actual for every demo step.
