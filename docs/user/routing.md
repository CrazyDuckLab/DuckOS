# Routing

In Full mode, open **Routing**. Start with the destination address and the source of the traffic. A router and a laptop behind it can use different routes to the same destination.

## Trace a route

Find the matching prefix. Check the next hop and outgoing interface. If the route looks right but the client takes a different path, check the policy rules and the routing table that applies to that client.

For a static route, check that the next hop is reachable on the selected link. Review the change and keep the management path open while you test.

## Check a BGP change

After editing a neighbor, check the peer address and remote AS. When the panel asks for confirmation, review the change before the deadline. After confirmation, check the neighbor state and look for the advertised prefix on the other router.

An **Established** session means the peers are connected. To check forwarding, send traffic from a client and verify the return route. If a prefix is missing, compare the advertised network and the route maps at both ends.

[WAN](wan.md) · [Safe Apply](safe-apply.md) · [Route compilation](../route-compilation.md)
