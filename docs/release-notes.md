# DuckOS 1.0.3

Choose English, Russian, German or Spanish before creating the first owner account. The labels, prompts and errors change immediately. The dashboard opens in the same language and theme, and remembers your choices in this browser.

The sign-out button now asks the router to close the session as well as clearing the token from the tab. After the first owner signs out, the next person sees the ordinary sign-in form.

This release includes the network adapter check and the narrow-screen layout introduced in [1.0.2](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.2).

## Install on Debian 13

Use a fresh machine with systemd, curl, CA certificates, a network adapter and console access. Review [the installer](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.3/get.sh) and check the hostname before typing `yes`. DuckOS enables systemd-networkd and takes over startup for FRR and WireGuard.

```bash
curl -fsSL https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.3/get.sh | sudo bash
```

[Manual installation and checksums](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.3/docs/install.md#manual-installation) · [Platform coverage](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.3/docs/compatibility.md) · [Previous release](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.2)

Already running DuckOS? Keep your configuration. The archives below are for fresh installs. [In-place updates](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.3/docs/user/updates-and-rollback.md) require a signed `.duck` package.

## На русском

Теперь язык можно выбрать до создания первой учётной записи. Подписи полей, подсказки и сообщения об ошибках сразу меняются. В панели сохраняются те же язык и тема. Доступны русский, английский, немецкий и испанский.

При выходе панель удаляет токен из вкладки и отправляет роутеру запрос на завершение сеанса. Если выйти сразу после первой настройки, откроется обычная форма входа.

В выпуск также вошли проверка сетевых карт перед установкой и исправление вёрстки на телефонах из версии 1.0.2.

Команда выше подходит для чистой Debian 13. Для обновления работающего роутера нужен подписанный пакет `.duck`. Сохраните действующую конфигурацию.

[Установка и первый вход](https://github.com/CrazyDuckLab/DuckOS/blob/v1.0.3/docs/user/quick-start-ru.md) · [Руководство со снимками экрана](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.3/DuckOS-guide-RU.html)
