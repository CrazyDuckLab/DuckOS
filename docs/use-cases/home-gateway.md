# Trying DuckOS as a home router

Use a spare machine and one test client. Leave your current router in place until the client can get online through DuckOS. Keep the test LAN separate so two DHCP servers cannot answer the same request.

1. Record your uplink settings, VLAN IDs, DNS servers, DHCP reservations and the address you use for administration.
2. [Install DuckOS](../install.md). Identify the cables and assign the [WAN](../user/wan.md) and [LAN](../user/lan-vlan.md) ports. Use different subnets on each side.
3. Connect the client. Check the address, gateway and DNS server it received. Renew the lease, resolve a local name and open an external site.
4. If you have a guest VLAN, check that a guest can get online and cannot reach private devices or the admin panel.
5. Reboot the test router and repeat the client checks. Keep your console open while testing [Safe Apply](../user/safe-apply.md).

If browsing fails, check [DNS and DHCP](../user/dns-dhcp.md), [routing](routing.md) and [firewall rules](../user/firewall.md) in that order.
