# Installing DuckOS on an ARM board

Start with Debian 13 and systemd. The [installer](../install.md) checks both the Debian architecture and the running kernel. A board with a 64-bit CPU can still have a 32-bit operating system.

| Output of `dpkg --print-architecture` | DuckOS package |
| --- | --- |
| `arm64` | ARM64 |
| `armhf` on a compatible ARMv7 or newer kernel | ARMv7 |

We installed the ARM64 package in a Debian VM and tested service startup after reboot. The ARMv7 checks used emulation. See [platform coverage](../compatibility.md) for the differences.

For an ODROID XU4 or another physical board, check that Debian sees both network adapters before assigning ports. Keep a serial or local console available. Test a cold boot, a DHCP renewal and a transfer between clients. Watch CPU temperature, memory use and storage under load.

[Report your board and drivers](../hardware-compatibility.md) · [Hardware requirements](../hardware-support.md)
