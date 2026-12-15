# DuckOS

DuckOS turns a Debian 13 machine into a router. The web panel runs on the machine, alongside the API and command-line tools. You can manage a home network, separate guest devices on a VLAN or connect offices over WireGuard without a cloud account.

[Install DuckOS](docs/install.md) · [See the panel](docs/assets/screenshots/README.md) · [Read the user guide](docs/user/README.md)

## Hardware

The release includes AMD64, ARM64 and ARMv7 packages. The [platform matrix](docs/compatibility.md) lists the machines and tests behind each build. Wi-Fi and LTE depend on the adapter, driver and firmware. See [hardware support](docs/hardware-support.md) for reporting guidelines.

## Architecture

```text
Web UI → API → Engine → Privileged Agent → Linux
```

The Engine owns canonical desired configuration and product semantics. The
unprivileged API, Web UI and CLI share that semantic path. The root Agent
authenticates its caller and independently validates narrow, versioned operations.
Linux files and kernel objects are rendered or observed state, not the canonical
business model. There is no arbitrary root command interface.

## Core Technology

- Go for the control plane and privileged service.
- React and TypeScript for the management interface.
- SQLite for the implemented client metadata catalog; bounded revision and
  identity stores retain the documented JSON journal. Broader migration requires
  explicit durability and compatibility design.
- nftables for firewall and NAT; iproute2 for routing and link operations.
- tc for traffic control; systemd/networkd and dnsmasq for supervised host services.

## Development Rules

- Preserve API-first architecture and the Engine/Agent security boundary.
- Use transactional network changes and Safe Apply for dangerous mutations.
- Preserve management access independently of WAN/LAN roles, including single-NIC nodes.
- Keep installation safe for remotely administered systems; installation alone
  must not replace networking/firewall state or alter SSH access.
- Use actual observations in production; synthetic fixtures belong only in tests.
- Pass applicable tests and review the diff before merge or push; never force-push main.
- Keep secrets out of the repository, ordinary reads, logs and support bundles.
- Maintain IPv4/IPv6 and cross-architecture compatibility and bounded resource use.
- Test crash, reboot, power loss and disk pressure; retain last-known-good recovery.
- Stage updates beside Active and preserve one Previous rollback release.
- Record consequential decisions in ADRs and distinguish planned behavior from evidence.
- Make common workflows beginner-obvious while retaining exact expert inspection,
  as defined by the [UX acceptance contract](docs/ux-principles.md).

## Scope and testing

The [requirements catalog](docs/product-spec-1.0.md) describes the design. For the features in a specific release, start with the [release notes](docs/release-notes.md). Use the [testing guide](docs/testing.md) to reproduce checks locally.
