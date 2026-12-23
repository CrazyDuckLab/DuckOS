# DuckOS 1.0.4 user guide

[Первый вход](quick-start-ru.md) · [Проверка сети](network-ru.md) · [Обновление и откат](updates-and-rollback-ru.md) · [Screenshots](../assets/screenshots/README.md)

Already running DuckOS? Check `/opt/duckos/current/VERSION` and follow [updates and rollback](updates-and-rollback.md). The installation steps below are for a fresh machine.

## First connection

1. [Install DuckOS](../install.md) on a fresh Debian 13 machine.
2. [Open the dashboard](getting-started.md) through SSH and create the Owner account.
3. In [Full mode](full-mode.md), find the interface that carries your SSH session. Keep console access while you configure the other ports.
4. Use [Easy mode](easy-mode.md) to check connected devices. Read [Safe Apply](safe-apply.md) before changing an address or route remotely.

## Network and system settings

| What you need to do | Open |
| --- | --- |
| Find a device or page | [Easy mode](easy-mode.md) · [Full mode](full-mode.md) · [Search and Inspector](search-and-inspector.md) |
| Match a cable to a port | [Interfaces](interfaces.md) · [WAN](wan.md) |
| Check the address a client received | [LAN and VLAN](lan-vlan.md) · [DNS and DHCP](dns-dhcp.md) |
| Find out why a laptop can’t reach another network | [Routing](routing.md) · [Firewall](firewall.md) |
| Check a tunnel from both ends | [WireGuard](wireguard.md) · [Xray](xray.md) |
| Change a route remotely | [Safe Apply](safe-apply.md) · [Recovery](recovery.md) |
| Check a warning or a failed service | [System](system.md) · [Doctor](doctor-and-diagnostics.md) · [Troubleshooting](troubleshooting.md) |
| Maintain an existing router | [Updates and rollback](updates-and-rollback.md) |

## If something goes wrong

If SSH still works, reopen the panel and look up the operation in the journal. If you have lost access, use the console and follow the [recovery guide](recovery.md). Include the version and the first error message in any [support request](../../SUPPORT.md).
