# DuckOS 1.0.4

## Update an existing router

You can now install a signed `.duck` from GitHub Releases and keep your accounts and network settings. The first time, give the updater the signed copy of your **current** release. It checks the files on disk and saves a verified version to return to.

- Running 1.0.3? Follow [setup, update and rollback](https://github.com/CrazyDuckLab/DuckOS/blob/main/docs/user/updates-and-rollback.md), then upload the 1.0.4 package in Updates.
- Running 1.0.2? Go through [1.0.3](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.3) first. Use the same architecture at every step.
- Leave a minute between switches so systemd can restart the services. Sign back in and verify the running version, commit and health. Older dashboards can show success as soon as the request is queued.

The new Updates page shows the running build and distinguishes a pending request from a confirmed switch. Rollback switches software versions and retains current settings. If you have a custom build, an older release or your own update keys, check compatibility before proceeding.

## Fresh install on Debian 13

Use `get.sh` or a `.tar.gz` archive only on a fresh machine. Have console access and check the hostname before confirming. DuckOS enables systemd-networkd and manages startup for FRR and WireGuard.

```bash
curl -fsSL https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4/get.sh | sudo bash
```

[Installation and checksums](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.4/docs/install.md) · [Platform coverage](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.4/docs/compatibility.md)

## Как обновить работающий роутер

В выпуске появились подписанные пакеты `.duck`. При первом подключении службы понадобится пакет **уже установленной версии**. Служба проверит файлы на диске и сохранит этот выпуск для отката. Затем в панели можно выбрать пакет следующей версии.

- С 1.0.3 переходите на 1.0.4 по [инструкции с командами и ссылками](https://github.com/CrazyDuckLab/DuckOS/blob/main/docs/user/updates-and-rollback-ru.md).
- С 1.0.2 сначала перейдите на [1.0.3](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.3). На каждом шаге выбирайте свою архитектуру.
- Между переключениями выдержите минуту, чтобы не сработало ограничение systemd. После перезапуска служб войдите снова. Проверьте версию, коммит и результат проверки. Старая панель может сообщить об успехе уже при приёме команды.

Панель 1.0.4 показывает запущенную сборку и предупреждает, пока идёт переключение. Откат меняет версию программы. Учётные записи и текущие настройки сети сохраняются. Для более ранних и изменённых сборок или собственного ключа сначала проверьте совместимость.

Команда с `get.sh` выше предназначена для чистой Debian 13. [Первый вход](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.4/docs/user/quick-start-ru.md) · [Руководство со снимками экрана](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4/DuckOS-guide-RU.html)
