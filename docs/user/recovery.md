# Recovery basics

Start with the operation that failed. Keep console access and preserve the journal.

| Action                        | Component                                | Purpose                                                  |
|------------------------------|------------------------------------------|----------------------------------------------------------|
| Pre-network boot recovery   | `duck-network-recover.service` (systemd)  | Reconstruct host routes / rules from the durable journal. |
| Safe Apply rollback           | Engine + Agent                              | Restore the snapshot captured at Apply start.           |
| Update rollback               | Update supervisor                         | Revert to the previous `.duck` payload.                 |
| Owner reset                   | CLI                                       | Recover from a lost Owner account (Owner accounts only). |
| Service restart               | systemd (and Agent CLI)                    | Restart an unhealthy service.                            |

## Boot recovery

The `duck-network-recover.service` is a one-shot systemd unit that runs
**before** `systemd-networkd.service`. It is intentionally NOT
`PrivateNetwork=yes` because it needs to inspect host routes and rules
through rtnetlink. The unit is sandboxed through `IPAddressDeny=any`,
`RestrictAddressFamilies`, and an empty `CapabilityBoundingSet` so it
cannot reach the public network even though it has rtnetlink access.

The recovery reads the journal the Safe Apply controller writes, and
restores host routing state from it. The boot recovery is the safety
net for the case where the Engine dies or loses its connection to the
Agent during an Apply.

If boot recovery fails, use the console to check `duck-network-recover.service` and review the journal before changing any network settings.

## Safe Apply rollback

If the change is still pending, use **Rollback** to restore the previous settings. If the confirmation window has closed, check the operation in the journal. An expired timer or a disconnected browser cannot tell you whether the router completed recovery.

If the panel reports that recovery is required, keep the current evidence and use console access to inspect the services. See [troubleshooting](../troubleshooting.md).

## Update rollback

The update supervisor keeps the previous `.duck` payload on disk. If
the new payload fails to come up — the unit does not start, the Engine
does not respond, or the Agent does not reach steady state within the
window — the supervisor rolls back to the previous payload.

See [`docs/update-system.md`](../update-system.md) for the full
contract and the `Active + Previous` invariant.

## Owner reset

Use the [installed CLI](../cli-api.md) and stop `duck-api` before offline reset.
Keep console access and review the consequences before proceeding.


If the Owner account is lost and no other admin can recover it, the
last resort is `sudo /opt/duckos/current/bin/duck owner reset`.
This deletes every Owner account on the device. Other users are
preserved. Backups are written to `/var/backups/duckos-owner` before
the deletion.

After a reset, the device must be re-enrolled as a new Owner. Network
services are not restarted by the reset itself.

`owner reset` is deliberately not exposed in the web UI. It is a
last-resort CLI action and it is logged in the audit log.

## What recovery does NOT do

- Recovery does not roll back the durable journal. The journal is
  retained for inspection.
- Recovery does not delete Doctor findings. Findings are observations;
  the system keeps them.
- Recovery does not reset the audit log.
- Recovery does not delete the update `Active + Previous` pair.

## Get help

Include the build and architecture in a [support request](../../SUPPORT.md). If you see changes you do not recognize, use the [private reporting channel](../../SECURITY.md).
