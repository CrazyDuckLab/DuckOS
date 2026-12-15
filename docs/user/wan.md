# WAN connections

A WAN connection carries traffic to an upstream network. In **Network → Interfaces**, match the uplink to the physical port. Open **WAN connections** to check its address, gateway and DNS configuration.

If the router has multiple uplinks, check which source addresses and routing rules select each one. A successful request from the router does not tell you which uplink a client uses. Test from a device on the relevant LAN and check the return path.

Before you change a default route, keep a console open. If the panel offers [Safe Apply](safe-apply.md), check both Internet access and the management connection before confirming.

[Routing](routing.md) · [Interfaces](interfaces.md)
