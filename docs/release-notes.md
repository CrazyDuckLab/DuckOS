# DuckOS v1.0.0

A local networking platform for Debian 13. Manage interfaces, routes, tunnels and DNS from the same web panel, with a CLI and authenticated API for automation.

## Highlights

- Switch between Easy and Full modes, collapse navigation to seven icons and find a setting with keyboard search.
- Inspect an operation before applying it, reconnect to pending changes and verify the outcome in the journal.
- Manage WireGuard peers, check external tunnel status, preview a QoS plan and control FRR routing.
- Configure DHCP and DNS, and serve IPv6 router advertisements for delegated LAN prefixes.
- Install a self-contained web bundle and the matching DuckOS executables from one architecture-specific archive.

## Test coverage

The AMD64 network campaign used two Debian 13 VMs. It covered client-to-client WireGuard traffic, bidirectional TCP checksums, UDP replies, BGP and host-to-host VXLAN. An isolated pair of DuckOS systems sharing a Linux kernel carried tagged VLAN 10 and 20 traffic after startup with preconfigured state. A Linux client learned an IPv6 address from a router advertisement using a supplied test prefix. ARM64 and ARMv7 CLI and selected test cases ran under QEMU user-mode emulation.

**Hardware tests welcome** for Wi-Fi and LTE. Share the device model, driver and Debian version without credentials, private keys or identifying network data.

## Installation

Choose one archive for a fresh Debian 13 system. Verify it against SHA256SUMS and follow the [installation guide](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.0/docs/install.md). The archives are fresh-install packages. Signed OTA updates use a separate format and trust configuration.

[Русское руководство](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.0/docs/user/quick-start-ru.md) · [User guide](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.0/docs/user/README.md)
