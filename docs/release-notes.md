# DuckOS 1.0.1

On some machines, WireGuard tried to start before the agent had created its working directory. The web panel could open while WireGuard was still restarting. The agent now prepares that directory before systemd starts the launcher.

The installer also starts the route, traffic control and link services immediately. It checks all eight services, six launcher sockets and the authenticated API before it reports success.

The system overview now identifies stable packages as `production`. Development builds still show `test`.

## Install on Debian 13

Run this in Bash on a fresh machine with systemd, curl and console access. Check the hostname before you type `yes`. The [script](https://github.com/CrazyDuckLab/DuckOS/blob/main/get.sh) installs dependencies, enables systemd-networkd and takes over startup for FRR and WireGuard.

```bash
curl -fsSL https://raw.githubusercontent.com/CrazyDuckLab/DuckOS/main/get.sh | sudo bash
```

The command follows the current release. To install this exact version by hand, [verify the 1.0.1 archive](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.1/docs/install.md#manual-installation). For an existing installation, see [updates and rollback](https://github.com/CrazyDuckLab/DuckOS/blob/main/docs/user/updates-and-rollback.md). Do not clear the router’s configuration to force a fresh install.

## На русском

В версии 1.0.0 панель иногда открывалась раньше, чем запускался WireGuard. Теперь агент заранее создаёт нужный каталог. После установки можно сразу настраивать маршруты, интерфейсы и ограничение скорости. Перезагрузка для этого не нужна. В обзоре системы у стабильного выпуска теперь указано `production` вместо `test`.

[Первый вход и настройка](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.1/docs/user/quick-start-ru.md) · [Инструкция со снимками экрана](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.1/DuckOS-guide-RU.html)

[Platform coverage](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.1/docs/compatibility.md) · [Previous release](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.0)
