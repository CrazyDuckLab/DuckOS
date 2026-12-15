# Troubleshooting

## The panel will not open

Keep the [SSH tunnel](getting-started.md) open. On the router, check the services and the local HTTP endpoint.

```bash
systemctl is-active duck-api duck-agent
curl -fsS http://127.0.0.1:8080/api/v1/health
```

An HTTP response tells you the API is listening. If the panel still shows old data, check the Agent and the observation time. For installation errors, see [service logs](../install.md#failure-and-recovery).

## A change appears stuck

Reconnect and check the transaction ID and outcome. If your request timed out, the router may already have accepted it. Do not send it again until you have checked the [journal](safe-apply.md).

## A client has no Internet access

Check its address, gateway and DNS server. Test the gateway first, then an upstream address, then a DNS name. This narrows the problem to the [local network](lan-vlan.md), [routing](routing.md) or [name resolution](dns-dhcp.md).

## The VPN page is empty

Look for DuckOS peers under [WireGuard](wireguard.md). The external tunnel page only lists services managed outside DuckOS. If the page says the catalog is unavailable, retry the read before creating another peer.

[Recovery](recovery.md) · [Report a problem](../../SUPPORT.md)
