# Sharing a VPN profile with a client

These are design requirements for client exports. Check the [WireGuard guide](../user/wireguard.md) for the controls available in the current release.

A client profile can select several nodes. Each export format should use the same selected nodes and protocols. Test each format with the target app and record its version.

- A subscription QR code should contain exactly the URL shown by **Copy URL**.
- A WireGuard QR code, downloaded configuration and clipboard export should describe the same client.
- After rotating a key or token, check that the old export no longer grants access.
- Check the connection from a client outside the gateway’s LAN. A successful import only tells you the client understood the file.

Anyone with a working QR code or subscription URL may be able to use the connection. Keep those details out of screenshots, logs and support tickets. Use a disposable profile for documentation and revoke it before sharing the images.

[Single-port gateways](edge-node.md) · [Feature specification](../product-spec-1.0.md)
