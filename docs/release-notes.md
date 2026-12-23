# DuckOS 1.0.2

On a fresh VM with only the loopback interface (`lo`), the installer used to stop with an assertion error after it had already written files. It now checks the adapters first. Attach a network adapter, check that it appears in `ip -br link` and run the installer again. If a previous attempt left files on the machine, follow the [recovery guide](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.2/docs/user/recovery.md) before retrying.

On narrow phones the language and theme selectors used to push the page sideways. Both controls now fit above the owner setup and sign-in forms. The layout tests cover four languages and screen widths from 320 to 1440 pixels.

## Install on Debian 13

Use a fresh machine with systemd, curl, CA certificates, a network adapter and console access. Review [the installer](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.2/get.sh) and check the hostname before typing `yes`. DuckOS enables systemd-networkd and takes over startup for FRR and WireGuard.

```bash
curl -fsSL https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.2/get.sh | sudo bash
```

[Manual installation and checksums](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.2/docs/install.md#manual-installation) · [Platform coverage](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.2/docs/compatibility.md) · [Previous release](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.1)

Already running DuckOS? Keep your configuration. The archives below are for fresh installs. [In-place updates](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.2/docs/user/updates-and-rollback.md) require a signed `.duck` package.

## На русском

Раньше на виртуальной машине без сетевой карты установщик успевал записать часть файлов и падал с ошибкой `AssertionError`. Теперь он проверяет сеть в самом начале. Если команда `ip -br link` показывает только `lo`, подключите сетевой адаптер и повторите установку. Если после прошлой попытки остались файлы, сначала откройте [инструкцию по восстановлению](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.2/docs/user/recovery.md).

На телефоне переключатели языка и темы выходили за правый край экрана. Теперь при создании учётной записи владельца и при входе оба переключателя помещаются на экране даже при ширине 320 пикселей.

Команда выше подходит для чистой Debian 13. Для обновления работающего роутера нужен подписанный пакет `.duck`. Сохраните действующую конфигурацию.

[Установка и первый вход](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.2/docs/user/quick-start-ru.md) · [Руководство со снимками экрана](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.2/DuckOS-guide-RU.html)
