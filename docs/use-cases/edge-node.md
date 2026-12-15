# A VPN gateway with one network port

On a VPS, the same interface often carries SSH and tunnel traffic. Open the provider console before changing routes. Record how to reach the machine if the tunnel goes down.

Check the provider’s network rules and the [local firewall](../user/firewall.md) separately. Decide which addresses can reach the admin panel, which clients may use the tunnel and how replies will return to them.

For a [WireGuard](../user/wireguard.md) gateway, start with one client. Check the handshake, then resolve a name and transfer a file through the tunnel. If the gateway is the client’s Internet exit, verify the client’s public address for each IP family you use. Disconnect the tunnel and check whether traffic stops or switches to the intended backup route.

If one physical port also carries a local network, confirm that the switch passes the [VLAN tags](../user/lan-vlan.md) you assigned. DuckOS can report external NetBird tunnels. Use NetBird’s own tools to manage them.

[Client profiles](client-provisioning.md) · [Management access](../adr/0013-independent-management-policy.md)
