# DuckOS 1.0.1 user guide

[На русском](quick-start-ru.md) · [Screenshots](../assets/screenshots/README.md)

## First connection

1. [Install DuckOS](../install.md) on a fresh Debian 13 machine.
2. [Open the dashboard](getting-started.md) through SSH and create the Owner account.
3. In [Full mode](full-mode.md), find the interface that carries your SSH session. Keep console access while you configure the other ports.
4. Use [Easy mode](easy-mode.md) to check connected devices. Read [Safe Apply](safe-apply.md) before changing an address or route remotely.

## Network and system settings

| Topic                | Guide                                     |
|----------------------|-------------------------------------------|
| Easy Mode dashboard  | [easy-mode.md](easy-mode.md)              |
| Full Mode navigation | [full-mode.md](full-mode.md)              |
| Interfaces           | [interfaces.md](interfaces.md)            |
| WAN configuration   | [wan.md](wan.md)                          |
| LAN and VLAN         | [lan-vlan.md](lan-vlan.md)                |
| Routing              | [routing.md](routing.md)                  |
| Firewall             | [firewall.md](firewall.md)                |
| DNS and DHCP         | [dns-dhcp.md](dns-dhcp.md)                |
| WireGuard tunnels    | [wireguard.md](wireguard.md)              |
| Xray                 | [xray.md](xray.md)                        |
| Safe Apply           | [safe-apply.md](safe-apply.md)            |
| Global search and Inspector | [search-and-inspector.md](search-and-inspector.md) |
| System / Health      | [system.md](system.md)                    |
| Doctor / diagnostics | [doctor-and-diagnostics.md](doctor-and-diagnostics.md) |
| Updates / rollback   | [updates-and-rollback.md](updates-and-rollback.md) |
| Recovery basics      | [recovery.md](recovery.md)                |
| Troubleshooting      | [troubleshooting.md](troubleshooting.md)  |

## If something goes wrong

If SSH still works, reopen the panel and look up the operation in the journal. If you have lost access, use the console and follow the [recovery guide](recovery.md). Include the version and the first error message in any [support request](../../SUPPORT.md).
