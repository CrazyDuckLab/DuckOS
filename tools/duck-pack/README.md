# Sign an official DuckOS update

For installation, use the [user guide](../../docs/user/updates-and-rollback.md). This tool is for the release maintainer. Run it on a trusted signing machine outside CI. It uses Go's Ed25519 implementation and the same decoder as the installed supervisor.

1. Build the production release from a clean tag. Verify the archive checksum and the full commit against the release record. Confirm the archive matches the installed platform, including Xray, the launchers and the service files.
2. Use a private 32-byte Ed25519 seed file owned by the current user, mode `0600` in a private directory outside all checkouts. Keep a protected offline backup. Use the existing signing identity for subsequent releases. Only the public hex key belongs in Git, release assets and router trust.
3. Run this from the repository root with `ARCHIVE`, `ARCHIVE_SHA256`, `RELEASE_COMMIT` and `SEED_PATH` set to the verified inputs and absolute key path. This example produces the amd64 package for 1.0.3 → 1.0.4.

```sh
go run ./tools/duck-pack \
  -archive "$ARCHIVE" -sha256 "$ARCHIVE_SHA256" -commit "$RELEASE_COMMIT" \
  -from v1.0.3 -to v1.0.4 -arch amd64 -seed-file "$SEED_PATH" \
  -public-key "$(cat packaging/duckos-updates-v1.pub)" \
  -out duckos-v1.0.4-linux-amd64.duck
```

Repeat for `arm64` and `armv7`. The signed architecture for ARMv7 is `arm`. The same package enrolls an exact fresh install of its target version. For the first supported baseline only, use the installed version in both version arguments.

Before publication, independently verify each signature and compare every packaged file and mode to the original archive. Exercise enrollment, a corrupted signature, successful activation, rollback and restart on isolated systems. Keep previous files and tags intact. Publish only verified public artifacts and check the GitHub downloads against local digests.

The supervisor stays outside the switched tree. Changes to Debian, the installed supervisor or service units need their own maintenance plan. Replacing a key in Git cannot rotate existing trust on routers.
