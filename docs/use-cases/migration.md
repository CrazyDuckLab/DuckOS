# Moving from another router

DuckOS installs on Debian 13. There is no automatic conversion from a gateway backup, a firewall ruleset or a collection of Linux networking commands.

Before you switch, export the old configuration and store it privately. Record the details you will need to recreate each connection.

| Connection | What to keep | Test before switching |
| --- | --- | --- |
| Internet | Uplink method, provider VLAN, IPv4 and IPv6 settings | A client can reach the Internet and receive replies. |
| LAN | Subnets, reservations, local names and guest rules | A client renews its lease. Guest devices stay isolated. |
| VPN | Peers, permitted networks and routes | Clients on both sides can exchange data. |
| Administration | Trusted management paths and a recovery console | You can reconnect after a reboot and a rollback. |

Try the [new installation](../install.md) on an isolated network. Keep the old router and a record of the cabling until you can repeat each test. If a required feature is missing, leave the original router in service.

[Hardware](../compatibility.md) · [Recovery](../user/recovery.md) · [Home router checklist](home-gateway.md)
