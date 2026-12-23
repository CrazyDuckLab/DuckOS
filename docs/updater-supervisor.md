# Independent update supervisor

`duck-updater` is a root-owned service outside the replaceable release:
`/usr/libexec/duckos/duck-updater`. Its unit and executable are installed once;
normal update transactions never replace them. The copy in a build artifact is
installer input, not the executable used through `/opt/duckos/current`.

The Agent retains its existing sandbox. It sends only typed stage, activate,
rollback and status requests to `/run/duckos-updater/updater.sock`. The socket
directory is 0700, the socket is 0600, and Linux peer credentials must identify
UID 0. The updater has no TCP listener, arbitrary command endpoint, package
hooks, caller-selected executable path or caller-selected systemd unit.

The supervisor verifies Ed25519 signatures, bounded archive paths, native ELF
binaries and signed build identity. It selects only its trusted release tree.
Systemd restarts are limited to `duck-agent.service` and `duck-api.service`.
Activation health requires the selected executable digests to match the actual
systemd MainPID executables and an authenticated readiness response identifying
the expected running API version and commit. Offline WAN operation is not a
health failure.

Activation acceptance is asynchronous: `result: accepted` means queued work,
not a successful activation. Poll upgrade status. The independent supervisor
continues if the Agent or requesting client disconnects. Committed Active stays
the rollback before-image until health succeeds. Pending startup transactions
restore that release and verify it, rather than trusting the provisional link.
An unprovable recovery remains blocked.

The supported package path currently requires schema 1 → 1 and no host package
dependencies. Schema or Debian host mutations are rejected; they do not obtain
an implicit rollback guarantee. The signed `.duck` envelope contains a rootless tar archive, optionally compressed
as a single gzip stream. Official packages use gzip and include `bin/duck-agent`, `bin/duck-api`
and `BUILD-INFO.json` with version, 40-character commit and `linux/<arch>` target.

## Trust and installed baseline

Use the [one-time setup](user/updates-and-rollback.md) for official releases.
The installer provisions health credentials separately from release trust.
The [enrollment script](../scripts/enable-updates.sh) pins the public Ed25519
key, verifies the full installed tree and independent supervisor against the
signed current package, then invokes `--enroll-installed` in a private staging
directory. Only a verified baseline is promoted. The script refuses to
overwrite existing trust, state or service overrides.

The independent supervisor on a fresh v1.0.4 installation authenticates the
active package and compares its target version to the proposed source before
staging. A software upgrade leaves older independent supervisors in place.
Follow the published sequence one patch at a time. The standard release ID
is the exact version tag including the leading `v`.

The private `/var/lib/duckos-updater/workflow.json` journal is single-writer and
fsync/rename durable. Do not manually replace or delete it to clear an error.
Preserve it and the signed release artifacts for recovery diagnosis.
