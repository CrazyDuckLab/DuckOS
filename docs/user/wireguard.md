# WireGuard

In Full mode, open **VPN → WireGuard Servers** to check the tunnel address and listening port. **WireGuard Peers / Exports** lists the devices and routers that can connect.

## Connect two sites

For each peer, check the public key, endpoint and allowed addresses. The allowed addresses on the office router should include the remote LAN. Check the reverse direction on the remote router. Avoid overlapping subnets.

Generate some traffic and look for a recent handshake. Then test from a computer on each LAN. If the routers can ping each other but clients cannot, check the routes back to both LANs and the forwarding rules.

## Where did my tunnel go?

**Other tunnels / NetBird** lists external services. It can be empty while DuckOS is running WireGuard. Use the WireGuard pages to check tunnels that DuckOS manages.

The installer masks the native `wg-quick@.service` template. Starting a second manager for the same interface can change its settings. Keep private keys, preshared keys, client configurations and QR codes out of support requests.

[Routing](routing.md) · [Firewall](firewall.md) · [Xray](xray.md)
