# First login

[На русском](quick-start-ru.md) · [Test a home network](../use-cases/home-gateway.md)

Once the [installer](../install.md) reports that DuckOS is ready, you need an SSH login on the Debian machine and a browser on your computer. Keep a second way to reach the router, such as a VM console.

## Open the dashboard

The panel listens on the router’s loopback address. Run the following on your computer. Replace `user@192.0.2.10` with the same login and address you use for SSH.

```bash
ssh -N -L 8080:127.0.0.1:8080 user@192.0.2.10
```

An empty terminal after login is normal. Leave it open and visit [http://127.0.0.1:8080](http://127.0.0.1:8080). Closing this SSH session closes the connection to the panel. If another application already uses port 8080 on your computer, use `-L 8081:127.0.0.1:8080` and open `http://127.0.0.1:8081`.

## Create the Owner account

On first use, the panel asks for the bootstrap token. Read `/etc/duckos/api-token` privately on the router. Keep it out of screenshots, logs and support requests.

Choose a username, display name and unique password. The password must contain 15 to 128 characters and fit within 512 UTF-8 bytes. After enrollment, use your account to sign in. The bootstrap token cannot create a second Owner.

## Before changing the network

Use **Full → Network → Interfaces** to find the port carrying your SSH session. Compare its address with the one you used above. Leave it in place while you set up the LAN and WAN. If the panel asks you to confirm a change, test access from a second session first.

Press **Ctrl+K** or **⌘K** to find a page or device. Choose the language and theme on the sign-in page. The dashboard remembers them in this browser. Use the globe icon to switch languages after sign-in.

[Easy mode](easy-mode.md) · [Full mode](full-mode.md) · [Safe Apply](safe-apply.md) · [Troubleshooting](troubleshooting.md)
