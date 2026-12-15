# Safe Apply

Use Safe Apply to try a network change while you still have a way back. A confirmation window gives you time to check the new settings before you keep them. Some operations save directly. Check which action the panel offers before submitting a change.

## Before you apply

Keep console access and open a second session. Note the current management address, default route and the interface carrying SSH. Review the proposed changes. DuckOS can reject a change that would remove the management path.

## When the panel asks for confirmation

1. Check the transaction ID. If someone else made the change, contact them before acting on it.
2. Wait until the panel offers **Confirm**. While the change is still applying, the router may be restarting a service or checking the result.
3. From a second session, open a fresh connection. Test from a LAN client as well if you changed forwarding, DNS or a route.
4. Choose **Confirm** to keep the change or **Rollback** to restore the previous settings. Check the recorded result for the same transaction.

## If you lose the connection

Closing a tab does not cancel a change. When the confirmation window expires, the router attempts a rollback. A timer at zero only tells you the window closed.

Reconnect and look up the same operation in the journal. If the result is still unknown, refresh the status before trying again. A new pending change may belong to a different session. If the panel reports that recovery is required, use the console and follow the [recovery guide](recovery.md).

A successful rollback restores the settings covered by that operation. It cannot undo changes on a separate switch or upstream router.
