# CLI and API access

## Installed CLI

The release includes the web panel, the authenticated API and `/opt/duckos/current/bin/duck`. Use the absolute path when the CLI is outside your PATH.

`duck upgrade` reads update status. Use an authenticated session and the access options below. For activation and rollback, sign in as Owner and follow the [update guide](user/updates-and-rollback.md).

## Build the CLI from source

On a supported developer build host, use a clean checkout of the release tag
and the [pinned toolchain](development.md). Cross-builds must embed the release
source identity explicitly:


```bash
bash scripts/bootstrap.sh
make deps
bash -c 'source scripts/env.sh; CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-X github.com/CrazyDuckLab/DuckOS/pkg/buildinfo.Version=1.0.0-dev.$(git rev-parse --short=12 HEAD) -X github.com/CrazyDuckLab/DuckOS/pkg/buildinfo.Commit=$(git rev-parse HEAD)" -o .cache/duck ./cmd/duck'
```

For ARM64 use `GOARCH=arm64`; for ARMv7 use `GOARCH=arm GOARM=7`.
Transfer the resulting executable to the matching Linux host through your
administrator-controlled channel. Invoke it by its explicit path and inspect
`--help` and subcommand help before use. The release archive already contains the CLI. Offline `owner reset` requires root and a stopped API. It deletes the Owner and preserves a backup.

## Public API

The API binds to loopback at `127.0.0.1:8080`. Access it through the documented
[SSH forward](install.md). `/api/v1/health` is unauthenticated liveness;
`/api/v1/ready` and `/api/v1/overview` require bearer authentication. Use an
enrolled session and protect tokens from command arguments, logs and issues.

On the router, pass `--allow-insecure` for the default HTTP loopback endpoint and `--token-file` for a file containing the current session token. For example, with a private file at `~/.duck/token`, run `/opt/duckos/current/bin/duck upgrade --allow-insecure --output json`.

`GET /api/v1/upgrade` reports the current, candidate and previous releases. Compare the selected release with `buildVersion` and `buildCommit` from `GET /api/v1/ready`. An `accepted` response to an activation or rollback only confirms that the supervisor received the request. Sign in again after the API restarts.

[Shared API contracts](../shared/api/README.md) describe observation, identity,
network preview and simulation. CLI help is defined in `cmd/duck/main.go`.
Private `/agent/v1/*` IPC is not a public HTTP API. Network changes retain
Safe Apply validation, confirmation and rollback semantics.
