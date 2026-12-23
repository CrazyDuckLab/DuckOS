# Changelog

## v1.0.4

- Add signed `.duck` packages and a [one-time setup](docs/user/updates-and-rollback.md) with `enable-updates.sh`. The script verifies the installed release against its matching package before enabling the updater. The update path is v1.0.2 → v1.0.3 → v1.0.4.
- On fresh v1.0.4 installations, the supervisor checks the signed source version of each update against the active release. In-place updates leave the independent supervisor in place.
- Show when an activation or rollback request is still pending. The Updates page now reports the version and commit from the running API and lets you refresh the status after a restart.
- Explain the upload steps in English, Russian, German and Spanish. Check the file extension and encoded request size before uploading a package.

## v1.0.3

- Show owner setup and sign-in in English, Russian, German or Spanish. Carry the chosen language and theme into the dashboard.
- Request session revocation on sign-out. After initial setup, signing out brings back the standard login screen.
- Clarify installation traffic, update requirements and which beta reports describe earlier builds.

## v1.0.2

- Check network interfaces before writing files. On a loopback-only host the installer explains how to retry with a network adapter.
- Keep the language and theme selectors within the screen on phones during owner setup and sign-in.

## v1.0.1

- Show `production` in the system overview for stable release packages.
- Prepare the WireGuard runtime directory before the launcher starts.
- Start the route, traffic control and link services on first install. Verify service state, launcher sockets and authenticated API responses before reporting success.
- Add [one-command installation](docs/install.md) for fresh Debian 13 hosts.

## v1.0.0

- Updated navigation, duck mark and localized tunnel status.
- Improved Safe Apply status tracking, FRR lifecycle, WireGuard recovery, DNS, IPv6 advertisements and QoS.
- Added stable release identity checks for the three Linux packages.
- See the [release notes](docs/release-notes.md) and [installation instructions](docs/install.md).

## v0.1.0-beta.4

Xray Center prerelease; exact-source qualification is recorded with the GitHub release.

- Integrated server, client, subscription and node management from the accepted beta.4 lineage.
- Preserved fail-closed identity, authenticated trusted peer scope, durable revocation and protected-stdin CLI rotation/recovery.
- Backported durable catalog commit / uncertain-outcome protection and server deletion isolation.
- Restored the intended P050 Center route, with four-locale regression coverage.
- Retained Router Core F1–F8 security fixes and the ELF32/ELF64 installer correction.
- Removed laboratory reports from the current source snapshot while preserving Git history.
- Gave authorized full-package stage uploads bounded operation-specific deadlines; read-only and activation/rollback deadlines remain unchanged.
- Fixed full signed-update payload staging: bounded gzip tar, executable helpers, explicit modes under the private supervisor umask and mode readback. Incoming size and signature gates remain enforced.

See [scope and evidence](docs/qualification-beta4.md). Cross-builds do not imply physical ARM qualification.


## v0.1.0-beta.3

Prerelease candidate; publication requires owner authorization. Router Core F1–F8
security fixes, bounded privileged nft launcher, strict payload validation,
PCP/NAT-PMP corrections and startup/recovery hardening. Documentation and
release-snapshot cleanup preserve Router Core application source identity with the qualified
`2e0c5afa089649a3238c543a82624075a9bc816e` baseline.
The release also corrects the installer ELF32/ELF64 verifier (T-01) and documents
the existing artifact-level identity contract (T-02); helper executables are unchanged.
See [release notes](docs/release-notes.md) for actual qualification and limits.

## v0.1.0-beta.2

Beta prerelease; fresh installation only. No qualified beta.1 → beta.2 in-place upgrade.

- Added official AMD64, ARM64 and ARMv7 release artifacts with platform-specific verification.
- Bundled xray-core 26.3.27; qualified real VLESS/TLS and VLESS/REALITY client traffic on AMD64.
- Protected Xray credential materialization through Vault; corrected empty-inbound daemon lifecycle.
- Improved WireGuard launcher dispatch, peer materialization, address idempotence and boot startup; qualified two simultaneous two-node tunnels.
- Kept duck-agent at zero Linux capabilities and duck-wg-launcher at CAP_NET_ADMIN only.
- Added FRR launcher ownership and native daemon conflict handling; live AMD64 H10 BGP advertise/withdraw/restart passed.
- Fixed WireGuard peer dispatch through the launcher, terminal Speed Lab slot release, and bounded WireGuard startup reconciliation retries.
- Delivered Port Mapping backend, Trusted LAN enforcement, nftables lifecycle, TTL/revoke/cleanup, Wake-on-LAN and Speed Lab.
- Fixed RBAC/network objects, Easy / Full UI and runtime IPC/systemd reliability; retained EN/RU/DE/ES.

ARM64 and ARMv7 have build/artifact evidence but did not receive the complete AMD64 live matrix.
No UPnP IGD, SSDP/M-SEARCH, NAT-PMP or PCP protocol frontends are included.
See [release notes](docs/release-notes.md) and [qualification evidence](beta2-final-report.md).

## v0.1.0-beta.1

First public beta. Its historical scope, identity and limitations are preserved
in [the release record](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v0.1.0-beta.1).
