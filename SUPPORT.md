# DuckOS support

Search the [issue tracker](https://github.com/CrazyDuckLab/DuckOS/issues) first. If you suspect a security problem, use the [private reporting process](SECURITY.md) and keep the details out of public issues.

## Report a problem

[Open an issue](https://github.com/CrazyDuckLab/DuckOS/issues/new/choose) and choose the template that fits the problem. Tell us what you tried, what you expected and what happened. Include the first error message, the output of `cat /opt/duckos/current/VERSION` if available, your Debian release, CPU architecture and installation method.

For a Wi-Fi adapter, LTE modem or network card, include the model, driver and firmware version. For a documentation problem, link to the page and quote the step that led you astray.

## Keep these details private

Do **not** post, paste, or attach any of the following in any public
report:

- The Owner password or any user password.
- The bootstrap API token (`/etc/duckos/api-token`).
- API session tokens, refresh tokens, OAuth client secrets.
- WireGuard / frr / ed25519 / RSA private keys.
- Xray / subscription URLs, subscription credentials, or QR
  payloads that embed subscription URLs.
- Production network addresses, customer data, packet captures.
- Real hostnames or IP addresses of production gateways.

If your reproduction requires production data, reproduce it on an
isolated test network. If you cannot, see
[`SECURITY.md`](SECURITY.md) for the private reporting route.

## Support limits

Support is community based. There is no commercial service agreement or guaranteed fix date. Maintainers can help diagnose a problem from a redacted report. Keep control of your own router and never share login details or grant remote access through an issue.

## How we handle issues

- Read and triage public reports in the order they arrive.
- Acknowledge reports in the relevant issue tracker.
- Fix confirmed bugs in the next planned release.
- Update documentation when an error is confirmed.
- Refuse to engage with hostile or abusive communication.
- Keep the public tracker focused on actionable, evidence-backed
  reports.


[Installation](docs/install.md) · [Compatibility](docs/compatibility.md) · [Troubleshooting](docs/user/troubleshooting.md)
