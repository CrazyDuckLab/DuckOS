// page-strings.ts: per-page name and question translations (CA-012).
// The English source of truth stays in pages/registry.ts — pageName /
// pageQuestion fall back to it, so a page missing from a locale can
// never render a raw translation key. Every other locale must cover
// every page: tests/installer parity is asserted by the vitest suite
// (every registry id has n and q in ru, de and es). Technical protocol
// names (LACP, LLDP, MACsec, BGP, ...) are preserved verbatim.
import type { Locale } from "./messages";
import type { PageMeta } from "../pages/registry";

type Entry = { n: string; q: string };

const RU: Record<string, Entry> = {
  P007: {
    n: "Интерфейсы",
    q: "Какие интерфейсы существуют и в каком административном состоянии они находятся?",
  },
  P008: {
    n: "Мосты и FDB",
    q: "Какие мосты существуют и какие MAC-адреса они выучили?",
  },
  P009: {
    n: "Агрегирование / LACP",
    q: "Как агрегируются связанные каналы и активен ли LACP?",
  },
  P010: {
    n: "Защита от петель и штормов",
    q: "Заблокирован ли какой-либо порт для предотвращения петли?",
  },
  P011: {
    n: "Обнаружение / LLDP",
    q: "От каких соседей приходили кадры LLDP?",
  },
  P012: {
    n: "Port Security и Snooping",
    q: "На каких портах действуют ограничения MAC или DHCP snooping?",
  },
  P013: {
    n: "Зеркалирование / SPAN",
    q: "Какой трафик зеркалируется и на какой порт?",
  },
  P014: { n: "MACsec", q: "Активен ли MACsec на этом канале и каким ключом?" },
  P015: {
    n: "Ускорение и SR-IOV",
    q: "Какие offload-функции и виртуальные доступны?",
  },
  P016: {
    n: "Устойчивость L2 / OAM",
    q: "Активен ли link OAM и достижим ли удалённый узел?",
  },
  P017: {
    n: "WAN-подключения",
    q: "Какие аплинки WAN существуют и в каком они состоянии?",
  },
  P018: { n: "Мобильный / USB WAN", q: "Активны ли мобильные или USB-модемы?" },
  P019: {
    n: "Multi-WAN / Failover",
    q: "Какой аплинк активен и каков порядок переключения?",
  },
  P020: {
    n: "Качество каналов / SD-WAN",
    q: "Каковы задержка и потери на каждом пути?",
  },
  P021: {
    n: "DDNS",
    q: "Какие DDNS-провайдеры настроены и когда они обновлялись последний раз?",
  },
  P022: {
    n: "Сети / LAN / VLAN",
    q: "Какие LAN/VLAN существуют и каковы их подсети?",
  },
  P023: {
    n: "План адресации / IPAM",
    q: "Как распределено адресное пространство между VLAN и оверлеями?",
  },
  P024: {
    n: "Клиенты / устройства",
    q: "Какие устройства видны в каждом VLAN и каков возраст их аренды?",
  },
  P025: { n: "Wi-Fi", q: "Какие Wi-Fi сети вещаются и какие клиенты на них?" },
  P026: {
    n: "IPv6-адресация / PD",
    q: "Каков ваш IPv6-префикс и как он делегируется?",
  },
  P027: {
    n: "Маршруты / RIB / FIB",
    q: "Какие маршруты известны и какие установлены в ядро?",
  },
  P028: {
    n: "Policy Routing",
    q: "Какие правила policy routing направляют трафик по таблицам?",
  },
  P029: {
    n: "VRF / Route Leaking",
    q: "Какие VRF существуют и какие маршруты утекают между ними?",
  },
  P030: { n: "BGP", q: "Какие BGP-сессии настроены и что они анонсируют?" },
  P031: { n: "OSPF", q: "Какие OSPF-соседи и области активны?" },
  P032: {
    n: "IS-IS / RIP",
    q: "Какие IS-IS или RIP процессы активны и что они изучили?",
  },
  P033: {
    n: "BFD",
    q: "Какие BFD-сессии отслеживаются и в каком они состоянии?",
  },
  P034: {
    n: "Фильтры маршрутов / Redistribution",
    q: "Какие фильтры и редистрибуция применяются к маршрутам?",
  },
  P035: {
    n: "RPKI / BMP / FlowSpec",
    q: "Активны ли валидация RPKI, BMP или FlowSpec?",
  },
  P036: {
    n: "MPLS / Segment Routing",
    q: "Какие MPLS-метки и SR-пути активны?",
  },
  P037: {
    n: "VXLAN / EVPN",
    q: "Какие VXLAN-устройства и EVPN-инстансы существуют?",
  },
  P038: {
    n: "Multicast / Discovery Forwarding",
    q: "Какой multicast-трафик пересылается и куда?",
  },
  P039: {
    n: "IPv6 Transition / CGNAT",
    q: "Какие механизмы перехода IPv6 и CGNAT активны?",
  },
  P040: {
    n: "Резервирование шлюза / VRRP",
    q: "Активен ли VRRP и каков статус каждого шлюза?",
  },
  P067: {
    n: "QoS / планирование трафика",
    q: "Какие очереди и планировщики действуют на каждом канале?",
  },
  P041: {
    n: "Политики доступа",
    q: "Какие политики доступа применяются к клиентам?",
  },
  P042: {
    n: "Правила firewall",
    q: "Какие правила firewall действуют и в каком порядке?",
  },
  P043: {
    n: "NAT / опубликованные сервисы",
    q: "Какие сервисы опубликованы наружу и через какие правила?",
  },
  P044: {
    n: "Объекты firewall / фиды",
    q: "Какие объекты и внешние фиды используются в правилах?",
  },
  P045: {
    n: "Соединения / Conntrack",
    q: "Какие соединения сейчас отслеживаются?",
  },
  P046: {
    n: "Анализ firewall / защита",
    q: "Что показывает анализ правил и защита профиля?",
  },
  P047: {
    n: "Серверы WireGuard",
    q: "Какие серверы WireGuard настроены и кто подключён?",
  },
  P048: {
    n: "Пиры WireGuard / экспорт",
    q: "Какие пиры WireGuard существуют и как экспортируются конфигурации?",
  },
  P049: {
    n: "Серверы Xray",
    q: "Какие серверы Xray настроены и какие инбаунды активны?",
  },
  P050: {
    n: "Xray Center",
    q: "Какие узлы зарегистрированы в Center и каков их статус?",
  },
  P052: {
    n: "Другие туннели / NetBird",
    q: "Какие сторонние туннели активны?",
  },
  P053: {
    n: "DNS-резолвер / форвардинг",
    q: "Как разрешаются и пересылаются DNS-запросы?",
  },
  P054: {
    n: "DNS-зоны / записи",
    q: "Какие зоны и записи обслуживает локальный DNS?",
  },
  P055: {
    n: "Policy DNS / RPZ",
    q: "Какие DNS-политики и зоны ответов RPZ действуют?",
  },
  P056: {
    n: "DHCP-пулы / relay",
    q: "Какие DHCP-пулы обслуживаются и где работает relay?",
  },
  P057: {
    n: "Аренды / резервации",
    q: "Какие аренды выданы и какие адреса зарезервированы?",
  },
  P051: {
    n: "Подписки",
    q: "Какие подписки импортированы и когда они обновлялись?",
  },
  P058: {
    n: "Сервисы / слушатели",
    q: "Какие сервисы слушают порты на этом узле?",
  },
  P059: {
    n: "Сайты / reverse proxy",
    q: "Какие сайты опубликованы и как маршрутизируются запросы?",
  },
  P060: {
    n: "Сертификаты / ACME",
    q: "Какие сертификаты выпущены и когда истекают?",
  },
  P061: {
    n: "Внутренний PKI / SSH CA",
    q: "Какие внутренние CA существуют и что они подписали?",
  },
  P062: {
    n: "AAA / RADIUS / 802.1X",
    q: "Какие источники аутентификации обслуживают доступ?",
  },
  P063: {
    n: "Время / NTP / NTS / PTP",
    q: "Синхронизировано ли время и с какими источниками?",
  },
  P064: {
    n: "Телеметрия / интеграции",
    q: "Куда отправляется телеметрия и какие интеграции включены?",
  },
  P065: {
    n: "UPnP / NAT-PMP / PCP / Wake",
    q: "Какие автоматические пробросы портов запрошены клиентами?",
  },
  P066: {
    n: "Портал",
    q: "Как выглядит гостевой портал и какие сессии активны?",
  },
  P001: { n: "Обзор системы", q: "Каково текущее состояние системы и сети?" },
  P002: {
    n: "Кандидат и Safe Apply",
    q: "Какой кандидат конфигурации ожидает подтверждения?",
  },
  P003: {
    n: "История конфигураций",
    q: "Как менялась конфигурация и кто это делал?",
  },
  P004: {
    n: "Зависимости и владение",
    q: "Какими объектами владеет система и что от чего зависит?",
  },
  P005: { n: "Шаблоны", q: "Какие шаблоны конфигурации доступны?" },
  P006: {
    n: "Пользователи и роли",
    q: "Кто имеет доступ и какими полномочиями?",
  },
  P068: {
    n: "Резервное копирование",
    q: "Какие резервные копии существуют и как восстановиться?",
  },
  P069: {
    n: "Обновления",
    q: "Какая версия установлена и что доступно для обновления?",
  },
  P070: {
    n: "Лицензия и телеметрия",
    q: "Каковы условия лицензии и что отправляется наружу?",
  },
  P071: {
    n: "Оборудование и возможности",
    q: "Какое оборудование обнаружено и что оно умеет?",
  },
  P072: { n: "Питание и ИБП", q: "Каков статус питания и ИБП?" },
  P073: {
    n: "Сайты, репликация и HA",
    q: "Как настроена репликация и отказоустойчивость?",
  },
  P074: { n: "Провижининг и ZTP", q: "Как новые узлы вводятся в строй?" },
  P075: {
    n: "Миграции",
    q: "Как переносится конфигурация между устройствами?",
  },
  P076: {
    n: "Время и часы",
    q: "Как настроены системные часы и часовой пояс?",
  },
  P077: {
    n: "Поверхность API",
    q: "Какие операции доступны через публичный API?",
  },
  P078: {
    n: "Помощь по миграции",
    q: "Как подготовить устройство к переносу конфигурации?",
  },
  P079: {
    n: "Приватность",
    q: "Какие данные покидают устройство и как это ограничить?",
  },
  P080: { n: "Вебхуки", q: "Какие вебхуки настроены и когда они срабатывали?" },
  P081: {
    n: "О системе / сборка",
    q: "Какая сборка запущена и из какого исходника?",
  },
  P082: {
    n: "Инциденты",
    q: "Какие инциденты зафиксированы и каков их статус?",
  },
  P083: { n: "Журналы / живой просмотр", q: "Что пишут журналы прямо сейчас?" },
  P084: {
    n: "События / сетевой таймлайн",
    q: "Что происходило с сетью и в какой последовательности?",
  },
  P085: { n: "Аудит", q: "Кто и какие действия выполнял в системе?" },
  P086: {
    n: "Объяснение / What-if",
    q: "Почему принято то или иное решение и что изменится?",
  },
  P087: { n: "Топология", q: "Как устроена топология сети?" },
  P088: {
    n: "Сетевые инструменты / захват",
    q: "Какие диагностические инструменты доступны и что показывает захват?",
  },
  P089: {
    n: "Мониторинг / история / трафик",
    q: "Как менялись показатели и трафик во времени?",
  },
  P090: {
    n: "Duck Speed Lab",
    q: "Какова реальная скорость каналов при измерениях?",
  },
  P091: {
    n: "Duck Doctor / поддержка",
    q: "Что показывает автоматическая диагностика?",
  },
  P092: {
    n: "Хранение / переполнение",
    q: "Сколько места занято и что устарело?",
  },
  P093: {
    n: "Лаборатория / приёмка / отказы",
    q: "Какие приёмочные испытания и отказы зафиксированы?",
  },
  P094: { n: "Простой дом", q: "Что важно знать о вашей домашней сети?" },
  P095: {
    n: "Простой интернет",
    q: "Как подключён интернет и всё ли с ним в порядке?",
  },
  P096: {
    n: "Простые сети / Wi-Fi",
    q: "Какие сети и Wi-Fi настроены в простом режиме?",
  },
  P097: {
    n: "Простые устройства / доступ",
    q: "Какие устройства подключены и кому разрешён доступ?",
  },
  P098: {
    n: "Простая публикация",
    q: "Какие сервисы опубликованы в простом режиме?",
  },
  P099: {
    n: "Простой уход / восстановление",
    q: "Как восстановить работу после сбоя в простом режиме?",
  },
};

const DE: Record<string, Entry> = {
  P007: {
    n: "Schnittstellen",
    q: "Welche Schnittstellen existieren und in welchem administrativen Zustand sind sie?",
  },
  P008: {
    n: "Bridges und FDB",
    q: "Welche Bridges existieren und welche MAC-Adressen haben sie gelernt?",
  },
  P009: {
    n: "Bündelung / LACP",
    q: "Wie werden gebündelte Links aggregiert und ist LACP aktiv?",
  },
  P010: {
    n: "Schleifen- und Sturmschutz",
    q: "Ist ein Port gesperrt, um eine Schleife zu verhindern?",
  },
  P011: { n: "Discovery / LLDP", q: "Von welchen Nachbarn hat LLDP gehört?" },
  P012: {
    n: "Port Security und Snooping",
    q: "Auf welchen Ports gelten MAC- oder DHCP-Snooping-Beschränkungen?",
  },
  P013: {
    n: "Spiegelung / SPAN",
    q: "Welcher Verkehr wird gespiegelt und an welchen Port?",
  },
  P014: {
    n: "MACsec",
    q: "Ist MACsec auf diesem Link aktiv und mit welchem Schlüssel?",
  },
  P015: {
    n: "Beschleunigung und SR-IOV",
    q: "Welche Offloads und virtuellen Funktionen sind verfügbar?",
  },
  P016: {
    n: "L2-Resilienz / OAM",
    q: "Ist Link-OAM aktiv und ist die Gegenseite erreichbar?",
  },
  P017: {
    n: "WAN-Verbindungen",
    q: "Welche WAN-Uplinks existieren und wie ist ihr Zustand?",
  },
  P018: { n: "Mobil- / USB-WAN", q: "Sind mobile oder USB-Modems aktiv?" },
  P019: {
    n: "Multi-WAN / Failover",
    q: "Welcher Uplink ist aktiv und in welcher Reihenfolge wird umgeschaltet?",
  },
  P020: {
    n: "Pfadqualität / SD-WAN",
    q: "Wie sind Latenz und Verlust auf jedem Pfad?",
  },
  P021: {
    n: "DDNS",
    q: "Welche DDNS-Anbieter sind konfiguriert und wann haben sie zuletzt aktualisiert?",
  },
  P022: {
    n: "Netze / LAN / VLAN",
    q: "Welche LANs/VLANs existieren und welches Subnetz gehört dazu?",
  },
  P023: {
    n: "Adressplan / IPAM",
    q: "Wie ist der Adressraum auf VLANs und Overlays verteilt?",
  },
  P024: {
    n: "Clients / Geräte",
    q: "Welche Geräte sind in jedem VLAN sichtbar und wie alt ist ihre Lease?",
  },
  P025: {
    n: "Wi-Fi",
    q: "Welche WLAN-Netze werden gesendet und welche Clients sind darin?",
  },
  P026: {
    n: "IPv6-Adressierung / PD",
    q: "Wie lautet Ihr IPv6-Präfix und wie wird es delegiert?",
  },
  P027: {
    n: "Routen / RIB / FIB",
    q: "Welche Routen sind bekannt und welche im Kernel installiert?",
  },
  P028: {
    n: "Policy Routing",
    q: "Welche Policy-Routing-Regeln leiten Verkehr in welche Tabellen?",
  },
  P029: {
    n: "VRF / Route Leaking",
    q: "Welche VRFs existieren und welche Routen laufen zwischen ihnen?",
  },
  P030: {
    n: "BGP",
    q: "Welche BGP-Sitzungen sind konfiguriert und was annoncieren sie?",
  },
  P031: { n: "OSPF", q: "Welche OSPF-Nachbarn und -Bereiche sind aktiv?" },
  P032: {
    n: "IS-IS / RIP",
    q: "Welche IS-IS- oder RIP-Prozesse sind aktiv und was haben sie gelernt?",
  },
  P033: {
    n: "BFD",
    q: "Welche BFD-Sitzungen werden überwacht und in welchem Zustand sind sie?",
  },
  P034: {
    n: "Routenfilter / Redistribution",
    q: "Welche Filter und Redistribution gelten für Routen?",
  },
  P035: {
    n: "RPKI / BMP / FlowSpec",
    q: "Sind RPKI-Validierung, BMP oder FlowSpec aktiv?",
  },
  P036: {
    n: "MPLS / Segment Routing",
    q: "Welche MPLS-Labels und SR-Pfade sind aktiv?",
  },
  P037: {
    n: "VXLAN / EVPN",
    q: "Welche VXLAN-Geräte und EVPN-Instanzen existieren?",
  },
  P038: {
    n: "Multicast / Discovery Forwarding",
    q: "Welcher Multicast-Verkehr wird weitergeleitet und wohin?",
  },
  P039: {
    n: "IPv6-Transition / CGNAT",
    q: "Welche IPv6-Übergangsmechanismen und CGNAT sind aktiv?",
  },
  P040: {
    n: "Gateway-Redundanz / VRRP",
    q: "Ist VRRP aktiv und wie ist der Status jedes Gateways?",
  },
  P067: {
    n: "QoS / Traffic-Scheduling",
    q: "Welche Warteschlangen und Scheduler gelten auf jedem Link?",
  },
  P041: {
    n: "Zugriffsrichtlinien",
    q: "Welche Zugriffsrichtlinien gelten für Clients?",
  },
  P042: {
    n: "Firewall-Regeln",
    q: "Welche Firewall-Regeln gelten und in welcher Reihenfolge?",
  },
  P043: {
    n: "NAT / veröffentlichte Dienste",
    q: "Welche Dienste sind nach außen veröffentlicht und durch welche Regeln?",
  },
  P044: {
    n: "Firewall-Objekte / Feeds",
    q: "Welche Objekte und externen Feeds werden in Regeln verwendet?",
  },
  P045: {
    n: "Verbindungen / Conntrack",
    q: "Welche Verbindungen werden gerade verfolgt?",
  },
  P046: {
    n: "Firewall-Analyse / Schutz",
    q: "Was zeigt die Regelanalyse und der Schutzprofil?",
  },
  P047: {
    n: "WireGuard-Server",
    q: "Welche WireGuard-Server sind konfiguriert und wer ist verbunden?",
  },
  P048: {
    n: "WireGuard-Peers / Exporte",
    q: "Welche WireGuard-Peers existieren und wie werden Konfigurationen exportiert?",
  },
  P049: {
    n: "Xray-Server",
    q: "Welche Xray-Server sind konfiguriert und welche Inbounds sind aktiv?",
  },
  P050: {
    n: "Xray Center",
    q: "Welche Knoten sind im Center registriert und wie ist ihr Status?",
  },
  P052: { n: "Andere Tunnel / NetBird", q: "Welche Fremd-Tunnel sind aktiv?" },
  P053: {
    n: "DNS-Resolver / Forwarding",
    q: "Wie werden DNS-Anfragen aufgelöst und weitergeleitet?",
  },
  P054: {
    n: "DNS-Zonen / Einträge",
    q: "Welche Zonen und Einträge bedient das lokale DNS?",
  },
  P055: {
    n: "Policy-DNS / RPZ",
    q: "Welche DNS-Richtlinien und RPZ-Response-Zonen sind aktiv?",
  },
  P056: {
    n: "DHCP-Bereiche / Relay",
    q: "Welche DHCP-Bereiche werden bedient und wo läuft das Relay?",
  },
  P057: {
    n: "Leases / Reservierungen",
    q: "Welche Leases wurden vergeben und welche Adressen reserviert?",
  },
  P051: {
    n: "Abonnements",
    q: "Welche Abonnements wurden importiert und wann aktualisiert?",
  },
  P058: {
    n: "Dienste / Listener",
    q: "Welche Dienste lauschen auf diesem Knoten auf Ports?",
  },
  P059: {
    n: "Sites / Reverse Proxy",
    q: "Welche Sites sind veröffentlicht und wie werden Anfragen geroutet?",
  },
  P060: {
    n: "Zertifikate / ACME",
    q: "Welche Zertifikate wurden ausgestellt und wann laufen sie ab?",
  },
  P061: {
    n: "Interne PKI / SSH-CA",
    q: "Welche internen CAs existieren und was haben sie signiert?",
  },
  P062: {
    n: "AAA / RADIUS / 802.1X",
    q: "Welche Authentifizierungsquellen bedienen den Zugang?",
  },
  P063: {
    n: "Zeit / NTP / NTS / PTP",
    q: "Ist die Zeit synchronisiert und mit welchen Quellen?",
  },
  P064: {
    n: "Telemetrie / Integrationen",
    q: "Wohin wird Telemetrie gesendet und welche Integrationen sind aktiv?",
  },
  P065: {
    n: "UPnP / NAT-PMP / PCP / Wake",
    q: "Welche automatischen Portweiterleitungen haben Clients angefordert?",
  },
  P066: {
    n: "Portal",
    q: "Wie sieht das Gästeportal aus und welche Sitzungen sind aktiv?",
  },
  P001: {
    n: "Systemübersicht",
    q: "Wie ist der aktuelle Zustand von System und Netz?",
  },
  P002: {
    n: "Kandidat und Safe Apply",
    q: "Welcher Konfigurationskandidat wartet auf Bestätigung?",
  },
  P003: {
    n: "Konfigurationshistorie",
    q: "Wie hat sich die Konfiguration geändert und wer hat es getan?",
  },
  P004: {
    n: "Abhängigkeiten und Besitz",
    q: "Welche Objekte besitzt das System und was hängt wovon ab?",
  },
  P005: { n: "Vorlagen", q: "Welche Konfigurationsvorlagen sind verfügbar?" },
  P006: {
    n: "Benutzer und Rollen",
    q: "Wer hat Zugriff und mit welchen Berechtigungen?",
  },
  P068: {
    n: "Backup und Restore",
    q: "Welche Sicherungen existieren und wie stellt man sie wieder her?",
  },
  P069: {
    n: "Updates und Upgrades",
    q: "Welche Version ist installiert und was ist als Update verfügbar?",
  },
  P070: {
    n: "Lizenz und Telemetrie",
    q: "Wie lauten die Lizenzbedingungen und was wird nach außen gesendet?",
  },
  P071: {
    n: "Hardware und Fähigkeiten",
    q: "Welche Hardware wurde erkannt und was kann sie?",
  },
  P072: {
    n: "Strom und USV",
    q: "Wie ist der Zustand von Stromversorgung und USV?",
  },
  P073: {
    n: "Sites, Replikation und HA",
    q: "Wie sind Replikation und Ausfallsicherheit konfiguriert?",
  },
  P074: {
    n: "Provisioning und ZTP",
    q: "Wie werden neue Knoten in Betrieb genommen?",
  },
  P075: {
    n: "Migrationen",
    q: "Wie wird eine Konfiguration zwischen Geräten übertragen?",
  },
  P076: {
    n: "Zeit und Uhr",
    q: "Wie sind Systemuhr und Zeitzone konfiguriert?",
  },
  P077: {
    n: "API-Oberfläche",
    q: "Welche Operationen bietet die öffentliche API?",
  },
  P078: {
    n: "Migrationshilfe",
    q: "Wie bereitet man ein Gerät auf den Umzug vor?",
  },
  P079: {
    n: "Privatsphäre",
    q: "Welche Daten verlassen das Gerät und wie lässt sich das begrenzen?",
  },
  P080: {
    n: "Webhooks",
    q: "Welche Webhooks sind konfiguriert und wann haben sie ausgelöst?",
  },
  P081: { n: "Über / Build", q: "Welcher Build läuft und aus welcher Quelle?" },
  P082: {
    n: "Vorfälle",
    q: "Welche Vorfälle wurden erfasst und wie ist ihr Status?",
  },
  P083: {
    n: "Protokolle / Live-Verfolgung",
    q: "Was schreiben die Protokolle gerade?",
  },
  P084: {
    n: "Ereignisse / Netz-Zeitlinie",
    q: "Was ist mit dem Netz passiert und in welcher Reihenfolge?",
  },
  P085: { n: "Audit", q: "Wer hat welche Aktionen im System ausgeführt?" },
  P086: {
    n: "Erklärung / What-if",
    q: "Warum wurde eine Entscheidung getroffen und was ändert sich?",
  },
  P087: { n: "Topologie", q: "Wie ist die Netztopologie aufgebaut?" },
  P088: {
    n: "Netzwerkzeuge / Capture",
    q: "Welche Diagnosewerkzeuge gibt es und was zeigt der Capture?",
  },
  P089: {
    n: "Monitoring / Historie / Verkehr",
    q: "Wie haben sich Kennzahlen und Verkehr über die Zeit entwickelt?",
  },
  P090: {
    n: "Duck Speed Lab",
    q: "Wie hoch ist die gemessene Echtgeschwindigkeit der Leitungen?",
  },
  P091: {
    n: "Duck Doctor / Support",
    q: "Was zeigt die automatische Diagnose?",
  },
  P092: {
    n: "Speicher / Platzdruck",
    q: "Wie viel Platz ist belegt und was ist veraltet?",
  },
  P093: {
    n: "Labor / Abnahme / Fehlerbelege",
    q: "Welche Abnahmetests und Fehlerbelege sind erfasst?",
  },
  P094: {
    n: "Einfaches Zuhause",
    q: "Was ist über Ihr Heimnetzwerk wichtig zu wissen?",
  },
  P095: {
    n: "Einfaches Internet",
    q: "Wie ist das Internet angebunden und ist alles in Ordnung?",
  },
  P096: {
    n: "Einfache Netze / Wi-Fi",
    q: "Welche Netze und WLANs sind im einfachen Modus eingerichtet?",
  },
  P097: {
    n: "Einfache Geräte / Zugang",
    q: "Welche Geräte sind verbunden und wem ist Zugang erlaubt?",
  },
  P098: {
    n: "Einfaches Veröffentlichen",
    q: "Welche Dienste sind im einfachen Modus veröffentlicht?",
  },
  P099: {
    n: "Einfache Pflege / Wiederherstellung",
    q: "Wie stellt man im einfachen Modus nach einem Fehler wieder her?",
  },
};

const ES: Record<string, Entry> = {
  P007: {
    n: "Interfaces",
    q: "¿Qué interfaces existen y en qué estado administrativo están?",
  },
  P008: {
    n: "Puentes y FDB",
    q: "¿Qué puentes existen y qué direcciones MAC han aprendido?",
  },
  P009: {
    n: "Agregación / LACP",
    q: "¿Cómo se agregan los enlaces y está activo LACP?",
  },
  P010: {
    n: "Protección contra bucles y tormentas",
    q: "¿Hay algún puerto bloqueado para evitar un bucle?",
  },
  P011: {
    n: "Descubrimiento / LLDP",
    q: "¿De qué vecinos se han recibido tramas LLDP?",
  },
  P012: {
    n: "Port Security y Snooping",
    q: "¿En qué puertos hay restricciones MAC o DHCP snooping?",
  },
  P013: {
    n: "Espejo / SPAN",
    q: "¿Qué tráfico se está reflejando y hacia qué puerto?",
  },
  P014: {
    n: "MACsec",
    q: "¿Está MACsec activo en este enlace y con qué clave?",
  },
  P015: {
    n: "Aceleración y SR-IOV",
    q: "Qué descargas y funciones virtuales están disponibles?",
  },
  P016: {
    n: "Resiliencia L2 / OAM",
    q: "¿Está el link OAM activo y es alcanzable el extremo remoto?",
  },
  P017: {
    n: "Conexiones WAN",
    q: "Qué enlaces WAN existen y en qué estado están?",
  },
  P018: { n: "WAN móvil / USB", q: "¿Hay módems móviles o USB activos?" },
  P019: {
    n: "Multi-WAN / Failover",
    q: "Qué enlace está activo y en qué orden se conmuta?",
  },
  P020: {
    n: "Calidad de ruta / SD-WAN",
    q: "Cuál es la latencia y la pérdida en cada camino?",
  },
  P021: {
    n: "DDNS",
    q: "Qué proveedores DDNS hay configurados y cuándo actualizaron por última vez?",
  },
  P022: {
    n: "Redes / LAN / VLAN",
    q: "Qué LAN/VLAN existen y cuál es su subred?",
  },
  P023: {
    n: "Plan de direccionamiento / IPAM",
    q: "Cómo se distribuye el espacio de direcciones entre VLAN y overlays?",
  },
  P024: {
    n: "Clientes / dispositivos",
    q: "Qué dispositivos se ven en cada VLAN y qué antigüedad tiene su concesión?",
  },
  P025: {
    n: "Wi-Fi",
    q: "Qué redes Wi-Fi se emiten y qué clientes hay en ellas?",
  },
  P026: {
    n: "Direccionamiento IPv6 / PD",
    q: "Cuál es su prefijo IPv6 y cómo se delega?",
  },
  P027: {
    n: "Rutas / RIB / FIB",
    q: "Qué rutas se conocen y cuáles están instaladas en el núcleo?",
  },
  P028: {
    n: "Policy Routing",
    q: "Qué reglas de policy routing dirigen el tráfico hacia qué tablas?",
  },
  P029: {
    n: "VRF / Route Leaking",
    q: "Qué VRF existen y qué rutas se filtran entre ellos?",
  },
  P030: { n: "BGP", q: "Qué sesiones BGP hay configuradas y qué anuncian?" },
  P031: { n: "OSPF", q: "Qué vecinos y áreas OSPF están activos?" },
  P032: {
    n: "IS-IS / RIP",
    q: "Qué procesos IS-IS o RIP están activos y qué han aprendido?",
  },
  P033: {
    n: "BFD",
    q: "Qué sesiones BFD se supervisan y en qué estado están?",
  },
  P034: {
    n: "Filtros de rutas / redistribución",
    q: "Qué filtros y redistribución se aplican a las rutas?",
  },
  P035: {
    n: "RPKI / BMP / FlowSpec",
    q: "Están activas la validación RPKI, BMP o FlowSpec?",
  },
  P036: {
    n: "MPLS / Segment Routing",
    q: "Qué etiquetas MPLS y rutas SR están activas?",
  },
  P037: {
    n: "VXLAN / EVPN",
    q: "Qué dispositivos VXLAN e instancias EVPN existen?",
  },
  P038: {
    n: "Multicast / Discovery Forwarding",
    q: "Qué tráfico multicast se reenvía y hacia dónde?",
  },
  P039: {
    n: "Transición IPv6 / CGNAT",
    q: "Qué mecanismos de transición IPv6 y CGNAT están activos?",
  },
  P040: {
    n: "Redundancia de pasarela / VRRP",
    q: "Está VRRP activo y cuál es el estado de cada pasarela?",
  },
  P067: {
    n: "QoS / programación de tráfico",
    q: "Qué colas y planificadores actúan en cada enlace?",
  },
  P041: {
    n: "Políticas de acceso",
    q: "Qué políticas de acceso se aplican a los clientes?",
  },
  P042: {
    n: "Reglas de firewall",
    q: "Qué reglas de firewall actúan y en qué orden?",
  },
  P043: {
    n: "NAT / servicios publicados",
    q: "Qué servicios están publicados y mediante qué reglas?",
  },
  P044: {
    n: "Objetos de firewall / feeds",
    q: "Qué objetos y feeds externos usan las reglas?",
  },
  P045: {
    n: "Conexiones / Conntrack",
    q: "Qué conexiones se están rastreando ahora?",
  },
  P046: {
    n: "Análisis de firewall / protección",
    q: "Qué muestran el análisis de reglas y el perfil de protección?",
  },
  P047: {
    n: "Servidores WireGuard",
    q: "Qué servidores WireGuard hay configurados y quién está conectado?",
  },
  P048: {
    n: "Pares WireGuard / exportaciones",
    q: "Qué pares WireGuard existen y cómo se exportan las configuraciones?",
  },
  P049: {
    n: "Servidores Xray",
    q: "Qué servidores Xray hay configurados y qué inbounds están activos?",
  },
  P050: {
    n: "Xray Center",
    q: "Qué nodos están registrados en el Center y cuál es su estado?",
  },
  P052: {
    n: "Otros túneles / NetBird",
    q: "Qué túneles de terceros están activos?",
  },
  P053: {
    n: "Resolutor DNS / reenvío",
    q: "Cómo se resuelven y reenvían las consultas DNS?",
  },
  P054: {
    n: "Zonas DNS / registros",
    q: "Qué zonas y registros sirve el DNS local?",
  },
  P055: {
    n: "DNS de políticas / RPZ",
    q: "Qué políticas DNS y zonas de respuesta RPZ están activas?",
  },
  P056: {
    n: "Ámbitos DHCP / relay",
    q: "Qué ámbitos DHCP se atienden y dónde actúa el relay?",
  },
  P057: {
    n: "Concesiones / reservas",
    q: "Qué concesiones se han dado y qué direcciones están reservadas?",
  },
  P051: {
    n: "Suscripciones",
    q: "Qué suscripciones se han importado y cuándo se actualizaron?",
  },
  P058: {
    n: "Servicios / escuchas",
    q: "Qué servicios escuchan puertos en este nodo?",
  },
  P059: {
    n: "Sitios / proxy inverso",
    q: "Qué sitios están publicados y cómo se enrutan las peticiones?",
  },
  P060: {
    n: "Certificados / ACME",
    q: "Qué certificados se han emitido y cuándo caducan?",
  },
  P061: {
    n: "PKI interna / SSH CA",
    q: "Qué CA internas existen y qué han firmado?",
  },
  P062: {
    n: "AAA / RADIUS / 802.1X",
    q: "Qué fuentes de autenticación atienden el acceso?",
  },
  P063: {
    n: "Hora / NTP / NTS / PTP",
    q: "Está la hora sincronizada y con qué fuentes?",
  },
  P064: {
    n: "Telemetría / integraciones",
    q: "A dónde se envía la telemetría y qué integraciones están activas?",
  },
  P065: {
    n: "UPnP / NAT-PMP / PCP / Wake",
    q: "Qué reenvíos automáticos de puertos han pedido los clientes?",
  },
  P066: {
    n: "Portal",
    q: "Cómo es el portal de invitados y qué sesiones están activas?",
  },
  P001: {
    n: "Resumen del sistema",
    q: "Cuál es el estado actual del sistema y de la red?",
  },
  P002: {
    n: "Candidato y Safe Apply",
    q: "Qué candidato de configuración espera confirmación?",
  },
  P003: {
    n: "Historial de configuración",
    q: "Cómo ha cambiado la configuración y quién lo hizo?",
  },
  P004: {
    n: "Dependencias y propiedad",
    q: "De qué objetos es dueña el sistema y qué depende de qué?",
  },
  P005: {
    n: "Plantillas",
    q: "Qué plantillas de configuración hay disponibles?",
  },
  P006: { n: "Usuarios y roles", q: "Quién tiene acceso y con qué permisos?" },
  P068: {
    n: "Copia de seguridad y restauración",
    q: "Qué copias existen y cómo se restauran?",
  },
  P069: {
    n: "Actualizaciones",
    q: "Qué versión está instalada y qué hay disponible para actualizar?",
  },
  P070: {
    n: "Licencia y telemetría",
    q: "Cuáles son los términos de la licencia y qué se envía al exterior?",
  },
  P071: {
    n: "Hardware y capacidades",
    q: "Qué hardware se ha detectado y qué sabe hacer?",
  },
  P072: {
    n: "Alimentación y SAI",
    q: "Cuál es el estado de la alimentación y del SAI?",
  },
  P073: {
    n: "Sitios, replicación y HA",
    q: "Cómo están configuradas la replicación y la tolerancia a fallos?",
  },
  P074: {
    n: "Aprovisionamiento y ZTP",
    q: "Cómo se dan de alta los nodos nuevos?",
  },
  P075: {
    n: "Migraciones",
    q: "Cómo se traslada la configuración entre equipos?",
  },
  P076: {
    n: "Hora y reloj",
    q: "Cómo están configurados el reloj del sistema y la zona horaria?",
  },
  P077: {
    n: "Superficie de la API",
    q: "Qué operaciones ofrece la API pública?",
  },
  P078: {
    n: "Ayuda de migración",
    q: "Cómo preparar un equipo para el traslado de configuración?",
  },
  P079: { n: "Privacidad", q: "Qué datos salen del equipo y cómo limitarlo?" },
  P080: {
    n: "Webhooks",
    q: "Qué webhooks hay configurados y cuándo se han disparado?",
  },
  P081: {
    n: "Acerca de / compilación",
    q: "Qué compilación está en ejecución y de qué origen?",
  },
  P082: {
    n: "Incidentes",
    q: "Qué incidentes se han registrado y en qué estado están?",
  },
  P083: {
    n: "Registros / seguimiento en vivo",
    q: "Qué escriben los registros ahora mismo?",
  },
  P084: {
    n: "Eventos / línea temporal de red",
    q: "Qué ha ocurrido en la red y en qué orden?",
  },
  P085: { n: "Auditoría", q: "Quién ha realizado qué acciones en el sistema?" },
  P086: {
    n: "Explicación / What-if",
    q: "Por qué se tomó una decisión y qué cambiaría?",
  },
  P087: { n: "Topología", q: "Cómo es la topología de la red?" },
  P088: {
    n: "Herramientas de red / captura",
    q: "Qué herramientas de diagnóstico hay y qué muestra la captura?",
  },
  P089: {
    n: "Monitorización / historial / tráfico",
    q: "Cómo han evolucionado las métricas y el tráfico?",
  },
  P090: {
    n: "Duck Speed Lab",
    q: "Cuál es la velocidad real de los enlaces en las mediciones?",
  },
  P091: {
    n: "Duck Doctor / soporte",
    q: "Qué muestra el diagnóstico automático?",
  },
  P092: {
    n: "Retención / presión de almacenamiento",
    q: "Cuánto espacio está ocupado y qué está obsoleto?",
  },
  P093: {
    n: "Laboratorio / aceptación / fallos",
    q: "Qué pruebas de aceptación y fallos están documentados?",
  },
  P094: {
    n: "Hogar sencillo",
    q: "Qué es importante saber de su red doméstica?",
  },
  P095: {
    n: "Internet sencillo",
    q: "Cómo está conectado Internet y va todo bien?",
  },
  P096: {
    n: "Redes sencillas / Wi-Fi",
    q: "Qué redes y Wi-Fi hay configurados en el modo sencillo?",
  },
  P097: {
    n: "Dispositivos sencillos / acceso",
    q: "Qué dispositivos están conectados y quién tiene acceso permitido?",
  },
  P098: {
    n: "Publicación sencilla",
    q: "Qué servicios están publicados en el modo sencillo?",
  },
  P099: {
    n: "Cuidado y recuperación sencilla",
    q: "Cómo recuperar el servicio tras un fallo en el modo sencillo?",
  },
};

const BUNDLES: Record<Exclude<Locale, "en">, Record<string, Entry>> = {
  ru: RU,
  de: DE,
  es: ES,
};

/** Localized page name; falls back to the registry's English source. */
export function pageName(locale: Locale, page: PageMeta): string {
  if (locale === "en") return page.name;
  return BUNDLES[locale]?.[page.id]?.n ?? page.name;
}

/** Localized page question; falls back to the registry's English source. */
export function pageQuestion(locale: Locale, page: PageMeta): string {
  if (locale === "en") return page.question;
  return BUNDLES[locale]?.[page.id]?.q ?? page.question;
}
