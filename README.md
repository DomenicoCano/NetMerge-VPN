# NetMerge VPN

[![Скачать EXE](https://img.shields.io/badge/%D0%A1%D0%BA%D0%B0%D1%87%D0%B0%D1%82%D1%8C-NetMerge--VPN.exe-brightgreen?style=for-the-badge&logo=windows)](https://github.com/DomenicoCano/NetMerge-VPN/releases/latest/download/NetMerge-VPN.exe)

Портативное приложение для Windows в одном исполняемом файле для суммирования скорости нескольких интернет-каналов (домашний Wi-Fi или Ethernet + смартфон в режиме USB-модема + дополнительный роутер) при постоянно включённом прокси-VPN (**Happ**, **Xray**, **v2rayN**, **sing-box**, **Mihomo/Clash**). Построено на базе [net-merge/net-merge](https://github.com/net-merge/net-merge) с переработкой маршрутизации под локальный SOCKS5-прокси VPN, защитой от зависаний при обрыве канала (`Zero-Freeze Failover`) и интерфейсом WebView2 на русском языке.

<p align="center">
  <img src="docs/screenshot-1.png" width="760" alt="NetMerge VPN — вкладка Обзор и VPN">
</p>

| Сетевые адаптеры и лимиты | Исключения (Мимо VPN) |
|---|---|
| <img src="docs/screenshot-2.png" width="440" alt="Вкладка Сетевые адаптеры"> | <img src="docs/screenshot-3.png" width="440" alt="Вкладка Исключения Мимо VPN"> |

## Установка и запуск

1. Скачайте [`NetMerge-VPN.exe`](https://github.com/DomenicoCano/NetMerge-VPN/releases/latest/download/NetMerge-VPN.exe) из раздела [Releases](https://github.com/DomenicoCano/NetMerge-VPN/releases/latest).
2. Запустите файл и подтвердите запрос прав администратора (UAC) — они требуются для создания виртуального сетевого адаптера `wintun.dll` и настройки таблицы маршрутизации Windows.
3. Убедитесь, что ваш VPN-клиент (**Happ**, **v2rayN** и др.) запущен в режиме **Системного прокси** (обычно SOCKS5 `127.0.0.1:10808`), а его собственный режим **TUN / VPN** выключен.
4. Подключите второй источник интернета (например, Android-смартфон по USB-кабелю с включённой точкой доступа **«USB-модем»** или второй Wi-Fi / кабель) и нажмите **«Включить»** в правом верхнем углу окна.
5. **Удаление программы:** отключите автозапуск во вкладке **«Настройки и Логи»** (удаляет задачу планировщика Windows `NetMerge-VPN`), нажмите **«Завершить работу»** (или **«Выход»** в трее) и удалите сам `NetMerge-VPN.exe` вместе с каталогами `%APPDATA%\net-merge` и `%LOCALAPPDATA%\NetMergeVPN`.

## Что умеет

- **Совместная работа с VPN без петель маршрутизации:** автоматически находит **Happ**, **Xray**, **sing-box**, **v2ray**, **Mihomo** и проверяет локальный SOCKS5-порт (`127.0.0.1:10808`). Весь трафик системы заворачивается в SOCKS5, а исходящие соединения самого процесса VPN выводятся мимо TUN и распределяются балансировщиком по всем физическим сетям.
- **Три стратегии распределения потоков:**
  - **Умное слияние** — быстрый старт и низкая задержка для веб-сёрфинга, балансировка тяжелых потоков с учётом пропускной способности, пинга (`PingMs`) и просадок под нагрузкой (`bufferbloat`);
  - **Максимум скорости** — распределяет все новые потоки по активным каналам;
  - **Резерв (Failover)** — держит мобильный модем в резерве и переключает потоки при деградации или обрыве основного канала.
- **Zero-Freeze Failover:** отслеживает активные сокеты и при падении сети, выдергивании кабеля или достижении лимита ГБ мгновенно закрывает зависшие соединения и переводит новые на рабочий канал (таймаут первичного набора `2.2` сек, CGNAT-безопасный keepalive `20`–`28` сек).
- **Раздельное туннелирование (Мимо VPN):** пресеты в один клик для **Steam**, **Торрентов (qBittorrent / uTorrent)**, **Epic Games**, **Battle.net / EA**, а также выбор любых запущенных `.exe` процессов — их трафик идет напрямую через все объединённые сети в обход VPN.
- **Защита от утечек:** встроенный **Kill Switch** (блокирует обычный трафик, если Happ выключен, оставляя работать исключения), DNS-over-TCP через SOCKS5 (RFC 1035) и принудительный откат QUIC/UDP `:443` на TCP при необходимости.
- **Контроль каналов и адаптеров:** автораспознавание Android USB-модема (`Remote NDIS`), отображение пинга (`мс`), расхода трафика за сессию, жёсткого лимита трафика в **ГБ** (`DataCapGB`) и ограничения скорости (`Мбит/с`) для каждого адаптера, встроенный 12-поточный **Speedtest** и восстановление после сна/гибернации Windows.

## Что проверено

- **Релизная сборка `v1.1.0`:** портативный `NetMerge-VPN.exe` (`13,03 МБ`, Windows 10/11 x64, `CGO_ENABLED=0`) со встроенной подписанной библиотекой WireGuard LLC `wintun.dll` `0.14.1`.
- **Статический анализ и автотесты:** `go vet ./...` без предупреждений и `go test -count=1 ./...` — пройдены тесты во всех 12 тестируемых пакетах (всего 15 пакетов в проекте: `cmd/net-merge`, `internal/engine`, `internal/icon`, `internal/nics`, `internal/provider`, `internal/state`, `internal/tray`, `internal/tun`, `internal/ui`, `internal/update`, `internal/vpn`, `internal/winmenu`, включая тесты маршрутизатора VPN, кэша `iphlpapi`, лимита трафика `DataCapGB`, `Zero-Freeze Failover` и HTTP/SSE API интерфейса).
- **Графический интерфейс WebView2:** исправлен запуск окна из-под процесса трея с правами администратора — процесс `_ui` запускается с пониженными правами (Medium-IL токен `explorer.exe` через `CreateProcessWithTokenW`), что устраняет белый экран WebView2 из-за блокировки GPU-композитора политикой Windows UIPI.
- **Проверка приватности:** исходное дерево и собранный `NetMerge-VPN.exe` просканированы скриптом `scan_privacy.py` (UTF-8, UTF-16LE, cp1251) — локальные пути сборки и данные пользователя отсутствуют.

## Известные ограничения

- **Предупреждение Windows SmartScreen:** `NetMerge-VPN.exe` не имеет платной EV-подписи кода (цифровая подпись есть только у встроенного драйвера `wintun.dll`). При первом запуске Windows может показать экран *«Система Windows защитила ваш компьютер»* — нажмите **«Подробнее» → «Выполнить в любом случае»**.
- **Потоковая балансировка (per-flow):** скорость суммируется между *несколькими* одновременными TCP/UDP-потоками (Steam, торренты, браузер, видео, встроенный Speedtest). Одно одиночное TCP-соединение не может превысить скорость одного канала.
- **Конфликт режимов TUN:** в клиенте Happ (или другом VPN) необходимо оставить включённым **Системный прокси**, а собственный режим **TUN** отключить, иначе два виртуальных TUN-драйвера будут перехватывать маршруты друг друга (интерфейс предупреждает о таком конфликте).
- **Не проверялось в этой сессии:** работа на Windows ARM64 и совместимость со сторонними антивирусными фаерволами с глубокой подменой трафика (SSL/TLS inspection). О проблемах пишите в [Issues](https://github.com/DomenicoCano/NetMerge-VPN/issues).

## Сборка из исходников

- **Требования:** Windows 10/11 (x64), PowerShell 5.1+, [Go](https://go.dev/) `1.27+` (`CGO_ENABLED=0`, компилятор C/GCC не требуется).
- **Сборка портативного EXE:**

```powershell
powershell -ExecutionPolicy Bypass -Command "& .\scripts\build-portable.ps1 -Version 1.1.0 -CopyToDesktop:$false"
```

Скрипт `scripts\build-portable.ps1` автоматически скачает `wintun.dll` (`0.14.1`) через `scripts\fetch-wintun.ps1` с проверкой SHA-256 и цифровой подписи WireGuard LLC, выполнит `go vet` и `go test`, соберёт ресурсы (`go-winres`) и скомпилирует `dist\NetMerge-VPN.exe` с флагом `-trimpath`.

> Если запускать `go test ./...` вручную на чистом клоне репозитория до запуска `build-portable.ps1`, сначала выполните `.\scripts\fetch-wintun.ps1 -OutDir internal\tun\embed`, так как пакет `internal/tun` встраивает `wintun.dll` через `//go:embed`.

## Контрольная сумма

- **Файл:** `NetMerge-VPN.exe` (`v1.1.0`)
- **SHA-256:** `39b0e2b98cf835f2f7014fe1f634ac8f2d535789fa589d2f6f3ded5c85d8a579`

## Состав репозитория

| Путь | Назначение |
|---|---|
| `cmd/net-merge/` | Точка входа, CLI, управление треем, автоподъём прав и режим `_ui` |
| `internal/vpn/` | Детектор Happ/Xray/sing-box, таблица PID сокетов `iphlpapi`, маршрутизатор SOCKS5 + Split-Tunneling, DNS-over-TCP |
| `internal/engine/` | Балансировщик, стратегии (`smart` / `max` / `failover`), `Zero-Freeze Failover`, замер пинга, лимиты ГБ и охлаждение модема |
| `internal/ui/` | Встроенный HTTP/SSE сервер, 12-поточный Speedtest, понижение токена `explorer.exe` для WebView2 и фронтенд (`web/`) |
| `internal/tun/` | Инициализация виртуального адаптера Wintun, извлечение подписанной `wintun.dll`, настройка маршрутов |
| `internal/nics/`, `internal/provider/` | Обнаружение физических адаптеров, автоопределение Android USB RNDIS, имена операторов и шлюзов |
| `internal/platform/`, `internal/state/`, `internal/tray/` | Сохранение настроек, автозапуск через Task Scheduler, меню системного трея |
| `scripts/` | Скрипты сборки `build-portable.ps1` и загрузки/проверки `fetch-wintun.ps1` |
| `packaging/icons/` | Иконка приложения, встраиваемая в `.exe` при сборке |
| `docs/` | Скриншоты интерфейса и иконка |

Скомпилированный `NetMerge-VPN.exe` и двоичный файл `wintun.dll` не хранятся в дереве git — готовый исполняемый файл публикуется в разделе [Releases](https://github.com/DomenicoCano/NetMerge-VPN/releases).

## Важно

Проект является независимой доработкой и не связан с разработчиками Happ, Xray или WireGuard LLC.

Основан на [net-merge/net-merge](https://github.com/net-merge/net-merge) (Rohit Mahto, лицензия [MIT](LICENSE)). Использует компоненты с открытым исходным кодом: [tun2socks](https://github.com/xjasonlyu/tun2socks) (MIT), [gVisor](https://github.com/google/gvisor) (Apache-2.0), [wintun](https://www.wintun.net/) (WireGuard Prebuilt Binaries License), [go-webview2](https://github.com/jchv/go-webview2) (MIT) и [fyne.io/systray](https://github.com/fyne-io/systray) (Apache-2.0) — подробнее в [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).
