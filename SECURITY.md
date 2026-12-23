# DuckOS security policy

Please [report suspected vulnerabilities privately](#reporting-a-vulnerability). For the implementation and trust boundaries, see the [security model](docs/security-model.md).

## Supported versions

Use the [current release](https://github.com/CrazyDuckLab/DuckOS/releases/latest) and include the exact installed version in reports. Community support is best effort. There is no guaranteed response time or formal security certification. Unlabelled builds and arbitrary source commits are outside release support.

The Agent runs as UID 0 with zero effective Linux capabilities. It still has access to root-owned files. The [beta.4 report](docs/qualification-beta4.md) records the historical review of that decision. The separate nftables launcher holds CAP_NET_ADMIN.

### Management binding

- The API / Engine (`duck-api`) binds **only** `127.0.0.1:8080` on the
  device. No LAN / routable listener is opened by the installer.
- The privileged Agent (`duck-agent`) does **not** expose a routable
  listener. It communicates with the Engine over a Unix-domain
  socket at `/run/duckos-agent/agent.sock`.
- An administrator reaches the dashboard by opening an SSH
  local-forward (`ssh -L 8080:127.0.0.1:8080 <user>@<duckos-ip>`)
  and visiting `http://127.0.0.1:8080` in the browser. There is no
  direct LAN HTTPS / mDNS / DNS-SD onboarding during setup.

### Identity and authentication

- DuckOS has exactly **one Owner** per installation. The Owner is the
  only role that can perform the first-time configuration and the
  bootstrap authentication.
- The first Owner is enrolled through the first-run screen, once, by
  presenting the bootstrap API token from `/etc/duckos/api-token`.
  After enrollment the bootstrap token cannot enroll another Owner.
- The session token is held in `sessionStorage` and expires
  automatically. Closing the browser ends the session.
- There is **no** built-in MFA, passkey, or WebAuthn support in this release. The Owner password is the only factor.
- Owner reset is available through the installed CLI. Follow [CLI availability](docs/cli-api.md) and the recovery
  guide; stop the API before offline recovery. It is logged in the audit log.

### Privilege separation

The four-tier boundary is enforced by the source code and the
unit systemd topology:

```
Browser UI (React / TypeScript)
   │   authenticated bearer
   ▼
Public API / Engine  (cmd/duck-api, internal/api, internal/engine)
   │   authenticated, versioned, role-checked
   ▼
Privileged Agent  (cmd/duck-agent, internal/agent)
   │   bounded, fixed, scoped Linux mutations
   ▼
Linux kernel + systemd + networkd + nftables + dnsmasq + frr + WireGuard + Xray
```

- The browser **must not** call the privileged Agent directly.
- The Agent **must not** expose arbitrary shell or arbitrary
  command execution. Its semantic RPC exposes bounded mutation
  operations only.
- The Linux adapters are the only path that mutates `/etc`, kernel
  state, network configuration, or service lifecycle.

Treat historical lab credentials as public. Replace any credentials reused elsewhere. Removing a file from the current branch leaves earlier versions in Git history.

### Safe Apply and rollback

For operations that offer **Safe Apply**, the journal records the result. If confirmation expires, the watchdog attempts to restore the previous settings. Review [Safe Apply](docs/user/safe-apply.md) before remote changes and keep console access.

A Safe Apply candidate that would orphan the management session is
rejected at validate, before the guard is installed. There is no
override.

### Update trust model

- Follow [updates and rollback](docs/user/updates-and-rollback.md) to verify
  `enable-updates.sh` before using it. The script sets up trust once using
  the signed `.duck` for the installed version and architecture. The updater
  verifies Ed25519 signatures against `/etc/duckos/update-keys`.
- A fresh installation can have just one release. During activation the
  supervisor keeps the verified running release available for recovery.
  If startup checks fail it attempts to restore that release. Confirm the
  result by checking the running version and commit.
- See [`docs/update-system.md`](docs/update-system.md) and
  [`docs/updater-supervisor.md`](docs/updater-supervisor.md).

### Recovery model

- Pre-networkd boot recovery unit (`duck-network-recover.service`)
  reconstructs host routes / rules from the durable journal before
  networkd comes up.
- Safe Apply rollback restores the snapshot captured at Apply start.
- Update rollback reverts to the previous `.duck` payload.
- The CLI exposes `sudo duck owner reset` for lost-Owner recovery.
  This is logged.

See [`docs/user/recovery.md`](docs/user/recovery.md).

## Reporting a vulnerability

Please report suspected vulnerabilities **privately**, not in a
public issue or discussion.

Use **GitHub Private Vulnerability Reporting** when available.

1. On the public DuckOS repository, open the **Security** tab.
2. Click **Report a vulnerability** to open a private advisory
   draft. The maintainer team is notified privately; the issue is
   never visible to the public until the maintainer chooses to
   disclose it.

If that route is not yet available to you, or you need a non-GitHub
route, contact the `CrazyDuckLab` repository owner through an
existing private channel and ask for a private reporting path.

Do **not** include the following in any public issue, discussion,
screenshot, or attachment:

- Exploit details, exploit payloads, or proof-of-concept code.
- Credentials, passwords, API tokens, session tokens, the bootstrap
  API token.
- Private keys (WireGuard, frr, RSA, ed25519), subscription URLs,
  client QR payloads.
- Production network addresses, customer data, packet captures, or
  internal hostnames.

If you have collected evidence and cannot reach a private channel,
**stop**. Do not publish. Open an issue requesting a private
contact channel; the maintainer team will reply with one.

## Acknowledgements

The DuckOS maintainer team is grateful to the security researchers
and administrators who report issues privately. We acknowledge
reports in the next planned release notes unless the reporter opts out.

## Limits

DuckOS has no formal security certification, CVE assignment process, public response deadline or bug bounty program. Keep Debian up to date, check the router’s SSH host key and use a trusted workstation. Use a unique Owner password.

Access checks cannot prevent every configuration mistake. Keep console access and verify the new connection before confirming a remote change.

## Related documentation

- [Security model](docs/security-model.md)
- [Safe Apply](docs/user/safe-apply.md)
- [Recovery](docs/user/recovery.md)
- [Update signature verification](docs/update-system.md)
- [Network traffic generated by DuckOS](docs/privacy-network-egress.md)
