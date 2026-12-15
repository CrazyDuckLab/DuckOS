# Doctor and diagnostics

Open **Doctor** and look for a finding that matches the symptom. Record the component, code, severity and message. A disk space warning can explain a failed save, for example, even if the network connection still works.

## What the status means

- A check that is still running has no result yet.
- If the request failed, refresh it and check the connection to the router.
- An empty result means the completed checks reported no findings. A client can still have a routing or DNS problem.

## Check the affected service

Compare the time of the warning with the event log and recent changes. If a client lost its address, check the [DHCP scope](dns-dhcp.md). For a tunnel, look at [peer handshakes and traffic](wireguard.md). After you correct a setting, repeat the original test from the affected device.

For a [support request](../../SUPPORT.md), include the version and the relevant error. Remove credentials, subscription URLs, QR codes and private network details.
