# DHCP and DNS

DHCP tells a client which address, gateway and DNS server to use. DNS answers questions about names. Check them separately when a device joins the network but cannot reach a service by name.

## Give clients an address

In Full mode, open **Services** and find DHCP. Select the client LAN and choose an address pool inside its subnet. Keep the router’s address and any static addresses outside the pool. Check whether another DHCP server already serves that segment.

For example, on `192.168.10.0/24` with the router at `192.168.10.1`, you could reserve `192.168.10.100` through `192.168.10.199` for clients. Review the change and follow the [confirmation steps](safe-apply.md) shown by the panel.

Renew the lease on a client. Check its address, gateway and DNS server. If the client got an unexpected address, check which server answered.

## Check a local DNS record

Add a name and address in the DNS editor. After you confirm, query the router directly from a LAN client. For example, if you added `printer.home.arpa` on the network above, try `dig @192.168.10.1 printer.home.arpa`. Compare the answer with the address you saved.

If a direct query works but the application still fails, check the client’s configured DNS server and cached answers.

[LAN and VLAN](lan-vlan.md) · [Diagnostics](doctor-and-diagnostics.md)
