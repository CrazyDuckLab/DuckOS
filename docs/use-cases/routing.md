# Choosing an uplink for a client

Suppose office laptops should use a VPN while guest devices keep the ordinary Internet connection. Write down what should happen when the VPN drops. Should office traffic stop or use a backup link?

Check which rule matches each client first. Test from both networks, including IPv6 where available. Confirm that replies take the expected path and that the router remains reachable for administration.

For two uplinks, try a failure beyond the gateway as well as a disconnected cable. A gateway can answer a ping while the provider has lost Internet access. Compare new and established connections during the outage and after the link recovers.

The [preview API](../../shared/api/network-preview.md) shows proposed routing rules. A preview alone does not install rules or switch providers. Check [active routes](../user/routing.md) and repeat the client tests after applying a change.

[Policy routing design](../adr/0012-fail-closed-ip-policy-routing.md) · [Testing](../testing.md)
