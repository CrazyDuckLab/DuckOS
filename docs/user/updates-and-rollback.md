# Updates and rollback

[По-русски](network-ru.md#обновление-и-восстановление)

The three `.tar.gz` downloads in [v1.0.1](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.1) are for fresh installations. If DuckOS is already running, leave the installation in place. The update service needs a signed `.duck` package, trusted update keys and a matching supervisor configuration.

Before scheduling downtime, check which version is active and whether a verified previous release is available. A fresh installation can have just one version. Keep console access so you can check the result if the router drops your connection.

The broader update design and its evidence requirements are documented in
[update-system.md](../update-system.md) and
[updater-supervisor.md](../updater-supervisor.md).
If installation failed, use the console and follow [recovery](recovery.md). Keep the installation files and identity data intact.
