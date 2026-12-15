# Firewall

DuckOS manages its rules in the `inet duckos` nftables table. In Full mode, open **Security → Firewall Rules**. Start with the direction of the traffic.

| Traffic | Chain |
| --- | --- |
| A laptop connects to the router itself | `input` |
| A device on one LAN connects to another LAN through the router | `forward` |
| A service on the router opens a connection | `output` |

Check the source, destination, protocol and rule order. Use a new connection to test a change. An existing session may keep working because the firewall already knows it.

During a network change, DuckOS can temporarily restrict forwarding. Check the [Safe Apply](safe-apply.md) status and journal before you troubleshoot a permanent rule. Keep console access and avoid editing the managed table by hand.

[Diagnostics](doctor-and-diagnostics.md) · [Recovery](recovery.md)
