# LAN and VLAN

Open **Network → Networks / LAN / VLAN** in Full mode. Look up the parent interface, VLAN ID and subnet for each network. Use [Interfaces](interfaces.md) to identify the physical port before changing the switch.

## Example with two VLANs

Suppose a single port connects the router to a managed switch. Office devices use VLAN 10 and guests use VLAN 20. Give each VLAN a different subnet and configure the link between the switch and router to carry both tags. Check the client ports on the switch as well.

1. Keep the management connection available while you set up the link.
2. On each network, check that a client gets an address from the correct [DHCP pool](dns-dhcp.md) and can reach its gateway.
3. Check traffic between networks against your routing and firewall rules. Separate VLANs can still exchange traffic through a router.

If only one VLAN works, compare the permitted tags at both ends of the link. On a virtual switch, check the guest adapter’s VLAN settings too. A working VXLAN tunnel does not test 802.1Q on the underlying switch.

[Safe Apply](safe-apply.md) · [Routing](routing.md)
