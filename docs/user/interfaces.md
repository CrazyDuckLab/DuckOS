# Interfaces

Open **Full → Network → Interfaces**. Match the interface name and address to the port you want to check. If you connected over SSH, first locate the address you used to sign in.

- **State** tells you whether Linux sees the link as up. A port can have a link but no route to the Internet.
- **MTU** is the largest packet the interface can send without fragmentation. If small requests work but larger transfers stall, compare the MTU at both ends of a tunnel.
- **Addresses** show which IPv4 and IPv6 networks the interface belongs to. Check the prefix length as well as the address.

Use the [WAN](wan.md), [LAN and VLAN](lan-vlan.md) or [WireGuard](wireguard.md) page for the network that uses the interface.
