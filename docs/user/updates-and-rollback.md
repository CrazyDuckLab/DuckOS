# Updates and rollback

Use the v1.0.1 release archives for fresh installations. An OTA update requires a signed `.duck` package, trusted update keys and the matching supervisor configuration. Keep a verified previous release and console access for rollback. An initial install can have an active version without a previous one.

The broader update design and its evidence requirements are documented in
[update-system.md](../update-system.md) and
[updater-supervisor.md](../updater-supervisor.md).
For installation failures use [recovery](recovery.md) with console access;
do not delete installation or identity state to bypass preflight.
