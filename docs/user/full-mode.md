# Full mode

Select **Full** at the top of the panel. The sidebar groups settings into seven sections. Collapse it to leave just the icons. Hover over an icon to see its name, or select it to expand that section. On a phone, use the menu button.

## Find a setting

Use **Ctrl+K** or **⌘K** to search. Try `WireGuard` for tunnels or an IP address for a device. Check the selected row before editing, especially if several devices have similar names.

| Task | Where to start |
| --- | --- |
| Identify a port | [Interfaces](interfaces.md) |
| Separate a guest network | [LAN and VLAN](lan-vlan.md) |
| Find the next hop | [Routing](routing.md) |
| Connect a peer | [WireGuard](wireguard.md) |
| Give a device a local name | [DNS and DHCP](dns-dhcp.md) |
| Investigate a warning | [Diagnostics](doctor-and-diagnostics.md) |

## Preview a bandwidth change

Find QoS and select the interface that carries the traffic. Generate a plan and check the direction and rate in the preview. Apply it, test with traffic on that interface, then confirm or roll back. If a change is already waiting for confirmation, check its deadline and owner before starting another.

Some pages only display what DuckOS found. On pages with a confirmation window, follow [Safe Apply](safe-apply.md).
