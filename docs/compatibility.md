# DuckOS v1.0.0 platform matrix

| Debian 13 target | Package | Environment |
| --- | --- | --- |
| x86-64 | amd64 | Two VMs and isolated Debian systems |
| AArch64 | arm64 | Cross-build, integrity verification and QEMU user-mode tests |
| ARMv7 hard-float | armv7 | Cross-build, integrity verification and QEMU user-mode tests |

Use a host with systemd and kernel support for the chosen networking functions. Wi-Fi and LTE depend on the adapter, driver and firmware. Hardware testing is welcome.

[Installation](install.md) · [Release notes](release-notes.md)
