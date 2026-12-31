# Sanitized E2E evidence

These files are captures from the real Virtax 0.1.27 cluster run. They preserve
IDs and service output needed to reproduce the checks, but no cluster key, token,
or private key. Run `grep -R -nE 'key_[0-9a-f]{6,}|Bearer [A-Za-z0-9._-]+' .`
before sharing captures copied from another environment.

`revoked-read.json` is an evidence copy of the revocation file, deliberately
mode `0644` for source distribution. It is **not** the runtime revocation file.
On the VM, the actual `/tmp/gw/revoked.json` was mode `0600`. The implementation
writes a temporary file in the same directory, chmods it `0600`, writes and
`fsync`s it, closes it, then atomically renames it over the destination. The
restart transcript shows a revoked token still denied after gateway restart
using that same runtime file. Evidence: `e2e-restart.log`.
