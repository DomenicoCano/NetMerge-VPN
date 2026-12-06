# NetMerge VPN

[![Скачать для Windows](https://img.shields.io/badge/%D0%A1%D0%BA%D0%B0%D1%87%D0%B0%D1%82%D1%8C-NetMerge--VPN.exe-brightgreen?style=for-the-badge&logo=windows)](https://github.com/DomenicoCano/NetMerge-VPN/releases/latest/download/NetMerge-VPN.exe)
[![Скачать для Android](https://img.shields.io/badge/%D0%A1%D0%BA%D0%B0%D1%87%D0%B0%D1%82%D1%8C-NetMerge--VPN--Android.apk-3DDC84?style=for-the-badge&logo=android&logoColor=black)](https://github.com/DomenicoCano/NetMerge-VPN/releases/latest/download/NetMerge-VPN-Android.apk)

Портативное приложение для **Windows** (в одном `.exe`) и **[Android](#версия-для-android)** (`.apk` без Root) для суммирования скорости нескольких интернет-каналов (Wi-Fi / Ethernet + 4G LTE / 5G или USB-модем) как при постоянно включённом VPN (**Happ**, **Xray**, **VLESS Reality**, **Trojan**, **Shadowsocks**, **VMess**), так и в прямом режиме без VPN. Построено на базе [net-merge/net-merge](https://github.com/net-merge/net-merge) с единым Go-движком балансировки, защитой от зависаний (`Zero-Freeze Failover`) и раздельным туннелированием.

<p align="center">
  <img src="docs/screenshot-1.png" width="760" alt="NetMerge VPN для Windows — вкладка Обзор и VPN">
</p>

| Сетевые адаптеры и лимиты | Исключения (Мимо VPN) |
|---|---|
| <img src="docs/screenshot-2.png" width="440" alt="Вкладка Сетевые адаптеры"> | <img src="docs/screenshot-3.png" width="440" alt="Вкладка Исключения Мимо VPN"> |

## Установка и запуск (Windows)

1. Скачайте [`NetMerge-VPN.exe`](https://github.com/DomenicoCano/NetMerge-VPN/releases/latest/download/NetMerge-VPN.exe) из раздела [Releases](https://github.com/DomenicoCano/NetMerge-VPN/releases/latest).
2. Запустите файл и подтвердите запрос прав администратора (UAC) — они требуются для создания виртуального сетевого адаптера `wintun.dll` и настройки таблицы маршрутизации Windows.
3. Убедитесь, что ваш VPN-клиент (**Happ**, **v2rayN** и др.) запущен в режиме **Системного прокси** (SOCKS5), а его собственный режим **TUN / VPN** выключен.
4. Подключите второй источник интернета (например, смартфон по USB-кабелю в режиме **«USB-модем»** или второй Wi-Fi / кабель) и нажмите **«Включить»** в правом верхнем углу окна.
5. **Удаление программы:** отключите автозапуск во вкладке **«Настройки и Логи»** (удаляет задачу планировщика Windows `NetMerge-VPN`), нажмите **«Завершить работу»** и удалите сам `NetMerge-VPN.exe` вместе с каталогами `%APPDATA%\net-merge` и `%LOCALAPPDATA%\NetMergeVPN`.

---

## Версия для Android

[![Скачать APK](https://img.shields.io/badge/%D0%A1%D0%BA%D0%B0%D1%87%D0%B0%D1%82%D1%8C-NetMerge--VPN--Android.apk-3DDC84?style=for-the-badge&logo=android&logoColor=black)](https://github.com/DomenicoCano/NetMerge-VPN/releases/latest/download/NetMerge-VPN-Android.apk)

Нативное Android-приложение (без Root-прав, **Android 10+**), объединяющее скорость **Wi-Fi + 4G LTE / 5G** через единый системный `VpnService`.

<p align="center">
  <img src="docs/android-1.png" width="260" alt="NetMerge VPN Android — Обзор, суммирование Wi-Fi и 4G">
  <img src="docs/android-2.png" width="260" alt="NetMerge VPN Android — встроенный Xray VPN и серверы">
  <img src="docs/android-3.png" width="260" alt="NetMerge VPN Android — раздельное туннелирование приложений">
</p>

### Установка и запуск на Android

1. Скачайте [`NetMerge-VPN-Android.apk`](https://github.com/DomenicoCano/NetMerge-VPN/releases/latest/download/NetMerge-VPN-Android.apk) на телефон и откройте файл. Разрешите установку из этого источника (Google Play Защита может предупредить о неизвестном разработчике, так как приложение не публикуется в Google Play).
2. При первом запуске разрешите уведомления (для отображения скорости в шторке) и по желанию отключите оптимизацию батареи для приложения на карточке вверху экрана, чтобы система не закрывала фоновую службу.
3. **Если нужен VPN:** откройте вкладку **«VPN»**, скопируйте ключ (`vless://`, `trojan://`, `ss://`, `vmess://`, `socks://`, JSON) или URL подписки в буфер обмена и нажмите **«Из буфера»** / **«Подписка»**.
4. Включите **Wi-Fi** и **Мобильную сеть (4G/5G)** и нажмите **«Включить»** на вкладке **«Обзор»** (подтвердите системный запрос Android на создание VPN-подключения).
5. Переключатель **«Шифрование через VPN»** работает на лету без остановки службы: при выключении VPN скорость Wi-Fi + 4G продолжает складываться напрямую.

### Что умеет версия для Android

- **Одновременное удержание Wi-Fi и 4G/5G без Root:** запрашивает оба транспорта параллельно через `ConnectivityManager.requestNetwork` (`TRANSPORT_WIFI` + `TRANSPORT_CELLULAR`) и привязывает каждый сокет через нативный Android NDK API `android_setsocknetwork` + `VpnService.protect` (с поддержкой мобильных сетей IPv6-only `464XLAT`).
- **Встроенный Xray-core (`v26.11.9`):** поддерживает `VLESS` (Reality, XTLS-Vision, TLS, WebSocket, gRPC, HTTPUpgrade, XHTTP), `Trojan`, `Shadowsocks`, `VMess`, `SOCKS5`, импорт подписок по URL и сырых JSON-конфигов (`mux` отключён для параллельной балансировки), а также подключение к внешнему локальному SOCKS5.
- **Мгновенный режим без VPN:** одним переключателем можно отключать VPN и продолжать суммировать скорость Wi-Fi + 4G напрямую для всех приложений.
- **Раздельное туннелирование приложений:** режим **«Мимо VPN (Wi-Fi+4G)»** (через UID-проверку сокетов — обходит VPN, но сохраняет суммирование Wi-Fi + 4G) и **«Вне TUN»** (полное исключение для банков и госсервисов).
- **Контроль лимитов и интерфейсов:** 3 стратегии (*Умное*, *Максимум*, *Резерв 4G*), лимиты трафика **в ГБ на сессию** и ограничение скорости в Мбит/с для 4G, встроенный 12-поточный **Speedtest** и плитка быстрых настроек в шторке Android.

---

## Что умеет (Windows)

- **Совместная работа с VPN без петель маршрутизации:** автоматически находит **Happ**, **Xray**, **sing-box**, **v2ray**, **Mihomo** и проверяет локальный SOCKS5-порт. Весь трафик системы заворачивается в SOCKS5, а исходящие соединения самого процесса VPN выводятся мимо TUN и распределяются балансировщиком по всем физическим сетям.
- **Три стратегии распределения потоков:** **Умное слияние**, **Максимум скорости** и **Резерв (Failover)** для экономии трафика мобильного модема.
- **Zero-Freeze Failover:** отслеживает активные сокеты и при падении сети, отключении кабеля или достижении лимита ГБ мгновенно закрывает зависшие соединения и переводит новые на рабочий канал (`2.2` сек первичный таймаут, CGNAT-совместимый keepalive `20`–`28` сек).
- **Раздельное туннелирование (Мимо VPN):** пресеты в один клик для **Steam**, **Торрентов (qBittorrent / uTorrent)**, **Epic Games**, **Battle.net / EA**, а также выбор любых запущенных `.exe` процессов.
- **Защита от утечек и контроль каналов:** встроенный **Kill Switch**, DNS-over-TCP через SOCKS5 (RFC 1035), автоперехват отказов QUIC/UDP `:443`, автораспознавание Android USB-модема (`Remote NDIS`), отображение пинга (`мс`), лимиты ГБ (`DataCapGB`) и встроенный 12-поточный **Speedtest**.

## Что проверено

- **Windows (`NetMerge-VPN.exe`):** сборка с `CGO_ENABLED=0` и встроенной подписанной `wintun.dll` `0.14.1`; `go vet ./...` и автотесты пакетов `cmd/net-merge`, `internal/engine`, `internal/icon`, `internal/nics`, `internal/provider`, `internal/state`, `internal/tun`, `internal/ui`, `internal/update`, `internal/vpn`, `internal/winmenu`; запуск GUI-окна WebView2 из-под процесса с правами администратора через Medium-IL токен `explorer.exe`.
- **Android (`NetMerge-VPN-Android.apk`):**
  - Модульные Go-тесты [`android/gobridge`](file:///e:/My%20PROgam/internet/android/gobridge) (`go test -count=1 ./android/gobridge`) — парсинг `vless://` (Reality, Vision), `trojan://`, `ss://`, `vmess://`, Base64-подписок, реальный старт встроенного `Xray 26.11.9`, горячее переключение `VPN <-> Direct` и UID Split-Tunneling.
  - Релизная сборка с R8 + `shrinkResources`, выравнивание ELF 16 KB (`arm64-v8a` + `x86_64`), проверка подписи `apksigner verify`.
  - Установка, запуск и отрисовка интерфейса проверены на физическом смартфоне под управлением Android 16 (`arm64-v8a`) и на чистом эмуляторе Android 15 (`x86_64`).
- **Приватность:** исходный код и оба артефакта проверены сканером `scan_privacy.py` (UTF-8, UTF-16LE, cp1251) — утечек имён профилей, путей сборки и личных данных нет.

## Известные ограничения

- **Предупреждения SmartScreen и Play Защиты:** файлы не имеют платной EV-подписи (на Windows подписана только встроенная `wintun.dll` от WireGuard LLC; APK подписан постоянным релизным ключом проекта). На Windows при первом запуске нажмите **«Подробнее» → «Выполнить в любом случае»**, на Android разрешите установку из внешнего источника.
- **Потоковая балансировка (per-flow):** скорость суммируется между *несколькими* одновременными соединениями (браузер, Steam, торренты, встроенный Speedtest); одно одиночное TCP-соединение не превысит скорость одного канала.
- **На Windows — режим Happ/VPN:** в стороннем VPN-клиенте должен быть включён режим **Системный прокси**, а его собственный **TUN** отключён во избежание конфликта маршрутов.
- **Не проверялось:** работа на Windows ARM64, 32-битных Android (`armeabi-v7a`) и замер реального суммирования сотовой сети оператора 4G + Wi-Fi в длительной поездке (тест на эмуляторе проверял интерфейс; замер пропускной способности сотового оператора зависит от тарифа и модема). О проблемах пишите в [Issues](https://github.com/DomenicoCano/NetMerge-VPN/issues).

## Сборка из исходников

### Windows (`NetMerge-VPN.exe`)
- **Требования:** Windows 10/11 x64, PowerShell 5.1+, [Go](https://go.dev/) `1.27+` (`CGO_ENABLED=0`, компилятор C/GCC не требуется).
```powershell
powershell -ExecutionPolicy Bypass -Command "& .\scripts\build-portable.ps1 -Version 1.2.0 -CopyToDesktop:$false"
```

### Android (`NetMerge-VPN-Android.apk`)
- **Требования:** JDK 21, Android SDK (Platform 35–37, Build-Tools 36), Android NDK `r27c+`, Gradle `9.6+`, Go `1.27+`.
```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build-android.ps1 -Version 1.2.0
```
*(Ключ подписи `*.jks` и `local.properties` автоматически остаются вне git.)*

## Контрольные суммы (`v1.2.0`)

| Файл | Назначение | SHA-256 |
|---|---|---|
| `NetMerge-VPN.exe` | Windows 10/11 (x64, `13,03 МБ`) | `39b0e2b98cf835f2f7014fe1f634ac8f2d535789fa589d2f6f3ded5c85d8a579` |
| `NetMerge-VPN-Android.apk` | Android 10+ (`arm64-v8a` + `x86_64`, `28,37 МБ`) | `fde5503d18c1eb4f7884700374fd233215315a98271d5c380e6bae9370872ed4` |

## Состав репозитория

| Путь | Назначение |
|---|---|
| `cmd/net-merge/` | Точка входа Windows-версии, CLI, трей, автоподъём прав и окно `_ui` |
| `internal/vpn/` | Детектор Happ/Xray/sing-box, таблица сокетов `iphlpapi`, маршрутизатор SOCKS5 + Split-Tunneling, DNS-over-TCP |
| `internal/engine/` | Общий балансировщик для ПК и Android (`smart` / `max` / `failover`), `Zero-Freeze Failover`, замер пинга и лимиты ГБ |
| `internal/nics/`, `internal/provider/` | Поиск физических адаптеров на ПК и нативная привязка `android_setsocknetwork` через `<android/multinetwork.h>` на Android |
| `internal/ui/`, `internal/tun/`, `internal/platform/`, `internal/state/`, `internal/tray/` | Веб-панель WebView2 для Windows, 12-поточный Speedtest, драйвер Wintun, сохранение настроек и меню трея |
| `android/gobridge/` | Go JNI-мост, парсер ссылок/подписок (`vless`, `trojan`, `ss`, `vmess`) и интеграция `Xray-core` с балансировщиком |
| `android/app/` | Android-приложение на Kotlin + Jetpack Compose (`NetMergeVpnService`, `MultiNetworkTracker`, 4 экрана UI, плитка) |
| `scripts/` | Скрипты сборки `build-portable.ps1` (Windows), `build-android.ps1` (Android) и загрузки `fetch-wintun.ps1` |
| `docs/` | Обезличенные скриншоты интерфейсов Windows и Android |

Скомпилированные `NetMerge-VPN.exe`, `NetMerge-VPN-Android.apk`, `wintun.dll`, `libnetmerge.so` и ключи подписи не хранятся в git — готовые бинарники публикуются в [Releases](https://github.com/DomenicoCano/NetMerge-VPN/releases).

## Важно

Проект является независимой разработкой и не связан с разработчиками Happ, Xray или WireGuard LLC.

Основан на [net-merge/net-merge](https://github.com/net-merge/net-merge) (Rohit Mahto, лицензия [MIT](LICENSE)). Использует компоненты с открытым исходным кодом: [tun2socks](https://github.com/xjasonlyu/tun2socks) (MIT), [gVisor](https://github.com/google/gvisor) (Apache-2.0), [Xray-core](https://github.com/XTLS/Xray-core) (MPL-2.0), [wintun](https://www.wintun.net/) (WireGuard Prebuilt Binaries License), [go-webview2](https://github.com/jchv/go-webview2) (MIT) и [fyne.io/systray](https://github.com/fyne-io/systray) (Apache-2.0) — подробнее в [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).
