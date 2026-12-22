# DuckOS roadmap

[DuckOS 1.0.1](release-notes.md) fixes a startup problem that could leave WireGuard restarting after the web panel was already available. On a fresh Debian 13 installation, the installer now waits for all eight services and checks the launcher sockets and API.

Next we want to test more Wi-Fi adapters and LTE modems, run DuckOS on a wider range of ARM devices and make the first network setup easier.

If you’ve tried DuckOS on your hardware, include the Debian version, device model, driver and the first step that worked differently from the [setup guide](user/getting-started.md). Leave out credentials and identifying addresses.

## Дальнейшие планы

В [DuckOS 1.0.1](release-notes.md) исправили запуск WireGuard. Раньше панель могла открыться, пока служба ещё перезапускалась. При установке на чистую Debian 13 установщик дожидается запуска всех восьми служб и проверяет сокеты и API.

Дальше хотим проверить больше адаптеров Wi-Fi и модемов LTE, испытать DuckOS на разных устройствах ARM и упростить первую настройку сети.

Если вы пробовали DuckOS на своём устройстве, укажите версию Debian, модель и драйвер. Напишите, на каком шаге результат разошёлся с [инструкцией](user/quick-start-ru.md). Уберите из отчёта пароли, ключи и адреса, по которым можно узнать вашу сеть.
