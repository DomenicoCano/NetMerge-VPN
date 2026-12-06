package com.netmerge.vpn.ui

import com.netmerge.vpn.core.AppBypassMode
import com.netmerge.vpn.core.PersistedSettings
import com.netmerge.vpn.core.VpnNode

object DemoData {
    val settings = PersistedSettings(
        vpnEnabled = true,
        activeNodeId = "demo1",
        killSwitch = true,
        strategy = "smart",
        nodes = listOf(
            VpnNode(
                id = "demo1",
                name = "Сервер #1 (Основной)",
                protocol = "VLESS Reality · TCP",
                host = "•••.•••.•••.•••",
                port = 443,
                rawUri = "",
                summary = "•••.•••.•••.•••:443",
                pingMs = 38
            ),
            VpnNode(
                id = "demo2",
                name = "Сервер #2 (Резервный)",
                protocol = "VLESS Reality · XHTTP",
                host = "•••.•••.•••.•••",
                port = 443,
                rawUri = "",
                summary = "•••.•••.•••.•••:443",
                pingMs = 46
            ),
            VpnNode(
                id = "demo3",
                name = "Сервер #3 (Европа)",
                protocol = "Trojan TLS · TCP",
                host = "•••.•••.•••.•••",
                port = 443,
                rawUri = "",
                summary = "•••.•••.•••.•••:443",
                pingMs = 54
            )
        ),
        appModes = mapOf(
            "org.example.video" to AppBypassMode.BYPASS_ACCEL,
            "org.example.game" to AppBypassMode.BYPASS_ACCEL,
            "org.example.bank" to AppBypassMode.EXCLUDE_TUN
        )
    )

    val live = LiveUiState(
        running = true,
        vpnActive = true,
        vpnStatusText = "Активен · Xray Core",
        totalDownMbps = 134.2,
        totalUpMbps = 38.4,
        vpnDownMbps = 112.0,
        vpnUpMbps = 31.2,
        directDownMbps = 22.2,
        directUpMbps = 7.2,
        adapters = listOf(
            AdapterUi(
                name = "wlan0",
                alias = "Домашний Wi-Fi",
                kind = "wifi",
                isp = "Провайдер #1",
                ip = "•••.•••.•••.•••",
                state = "up",
                enabled = true,
                downMbps = 83.4,
                upMbps = 24.1,
                active = 12,
                weightPct = 62,
                limitMbps = 0.0,
                phone = false,
                pingMs = 16.0,
                totalBytes = 1975684956L,
                dataCapGb = 0.0,
                capReached = false
            ),
            AdapterUi(
                name = "rmnet0",
                alias = "Мобильная сеть 4G",
                kind = "phone",
                isp = "Оператор #2",
                ip = "•••.•••.•••.•••",
                state = "up",
                enabled = true,
                downMbps = 50.8,
                upMbps = 14.3,
                active = 7,
                weightPct = 38,
                limitMbps = 0.0,
                phone = true,
                pingMs = 31.0,
                totalBytes = 671088640L,
                dataCapGb = 10.0,
                capReached = false
            )
        ),
        speedTest = SpeedTestUi(
            running = false,
            completed = true,
            progressPct = 100.0,
            currentMbps = 138.4,
            avgMbps = 131.0,
            peakMbps = 144.6,
            totalMb = 164.2
        )
    )

    val chartHistory: Map<String, List<Float>> = mapOf(
        "wlan0" to List(60) { i -> 74f + ((i * 7) % 18).toFloat() },
        "rmnet0" to List(60) { i -> 42f + ((i * 5) % 15).toFloat() }
    )

    val demoApps = listOf(
        InstalledAppItem("org.example.video", "Видеоплеер (пример)", isSystem = false, icon = null),
        InstalledAppItem("org.example.game", "Игровой клиент (пример)", isSystem = false, icon = null),
        InstalledAppItem("org.example.bank", "Банк / Госуслуги (пример)", isSystem = false, icon = null),
        InstalledAppItem("org.example.browser", "Браузер (пример)", isSystem = false, icon = null),
        InstalledAppItem("org.example.download", "Загрузчик файлов (пример)", isSystem = false, icon = null)
    )
}
