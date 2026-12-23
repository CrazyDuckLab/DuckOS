# Helping someone run DuckOS

Start with the version and the user’s goal. A fresh installation, changing a running router and recovering access require different instructions.

## Which version is installed?

Read `/opt/duckos/current/VERSION` and `/opt/duckos/current/BUILD-INFO.json` on the router. Match the user’s version to the [release notes](https://github.com/CrazyDuckLab/DuckOS/releases) before recommending a command. The source branch can be newer than the installed release.

The supported installation target is a fresh Debian 13 system with systemd. [Check the platform list](../compatibility.md) before choosing an archive. Treat older beta reports and design documents as historical context.

## Where to start

- [Installation](../install.md) covers the GitHub command, package verification and manual installation.
- [First login](../user/getting-started.md) covers SSH forwarding and Owner enrollment.
- [User guide](../user/README.md) lists configuration pages and diagnostic steps.
- [Updates and rollback](../user/updates-and-rollback.md) explains how to verify the installed version once and apply the next signed package from GitHub.
- [CLI and API](../cli-api.md) lists entry points. Check the installed CLI help for the exact command.
- [Troubleshooting](../user/troubleshooting.md) and [recovery](../user/recovery.md) cover existing installations.

## Before changing a router

Check the active management path and confirm that the administrator has console access. Describe what the command changes. Keep the final [Safe Apply](../user/safe-apply.md) decision with the person who can test connectivity. A timeout alone does not establish a rollback.

Do not suggest deleting configuration, identity files or the journal to force the installer to run. Use the [update guide](../user/updates-and-rollback.md) for installed systems. Never ask for passwords, tokens, private keys, complete client files, private subscription links or unredacted diagnostics.

The earlier [task map](task-map.md), [recipes](setup-recipes.md) and most of the [diagnostic tree](troubleshooting.md) describe beta builds. For 1.0.4 follow the user guide and the [current update checks](troubleshooting.md#decision-tree-update-issue).
