package com.netmerge.vpn.ui

import android.content.Intent
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.netmerge.vpn.core.PersistedSettings
import java.util.Locale

fun fmtMbps(v: Double): String = when {
    v < 0.05 -> "0.0"
    v < 9.95 -> String.format(Locale.US, "%.1f", v)
    else -> String.format(Locale.US, "%.0f", v)
}

fun fmtBytesRu(bytes: Long): String {
    if (bytes <= 0L) return "0 МБ"
    val gb = bytes.toDouble() / (1024.0 * 1024.0 * 1024.0)
    return if (gb >= 1.0) String.format(Locale.US, "%.2f ГБ", gb)
    else "${bytes / (1024L * 1024L)} МБ"
}

@Composable
fun OverviewScreen(
    vm: NetMergeViewModel,
    settings: PersistedSettings,
    live: LiveUiState,
    history: Map<String, List<Float>>,
    onNeedVpnPermission: (Intent) -> Unit,
    demoMode: Boolean = false
) {
    val ctx = LocalContext.current
    var ignoreBattery by remember(demoMode) { mutableStateOf(if (demoMode) true else vm.isBatteryOptimizationIgnored()) }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        if (!ignoreBattery) {
            Surface(
                color = NmColors.CardAlt,
                shape = RoundedCornerShape(14.dp),
                border = BorderStroke(1.dp, NmColors.Amber.copy(alpha = 0.5f))
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween
                ) {
                    Column(modifier = Modifier.weight(1f).padding(end = 8.dp)) {
                        Text("Стабильная работа в фоне", fontWeight = FontWeight.SemiBold, fontSize = 13.sp, color = NmColors.Amber)
                        Text("Отключите экономию заряда, чтобы Android/HyperOS не закрывал службу", fontSize = 12.sp, color = NmColors.Muted)
                    }
                    TextButton(onClick = {
                        runCatching { ctx.startActivity(vm.createBatterySettingsIntent()) }
                        ignoreBattery = vm.isBatteryOptimizationIgnored()
                    }) {
                        Text("Разрешить", color = NmColors.Amber)
                    }
                }
            }
        }

        if (live.lastError.isNotBlank()) {
            Surface(
                color = NmColors.Red.copy(alpha = 0.14f),
                shape = RoundedCornerShape(12.dp),
                border = BorderStroke(1.dp, NmColors.Red.copy(alpha = 0.5f))
            ) {
                Text(
                    text = "Ошибка: ${live.lastError}",
                    modifier = Modifier.fillMaxWidth().padding(12.dp),
                    color = Color(0xFFFCA5A5),
                    fontSize = 13.sp
                )
            }
        }

        // Main Hero Card: Start/Stop + Live Total Speed
        Surface(
            color = NmColors.Card,
            shape = RoundedCornerShape(18.dp),
            border = BorderStroke(1.dp, if (live.running) NmColors.Green.copy(alpha = 0.6f) else NmColors.Border)
        ) {
            Column(modifier = Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Box(
                            modifier = Modifier
                                .size(10.dp)
                                .clip(CircleShape)
                                .background(if (live.running) NmColors.Green else NmColors.Muted)
                        )
                        Text(
                            text = if (live.running) "Объединение активно" else "Остановлено",
                            fontWeight = FontWeight.Bold,
                            fontSize = 16.sp,
                            color = NmColors.Text
                        )
                    }
                    Button(
                        onClick = { vm.toggleStartStop(onNeedVpnPermission) },
                        colors = ButtonDefaults.buttonColors(
                            containerColor = if (live.running) NmColors.CardAlt else NmColors.Green,
                            contentColor = if (live.running) NmColors.Text else Color(0xFF042F2E)
                        ),
                        shape = RoundedCornerShape(12.dp)
                    ) {
                        Icon(
                            imageVector = if (live.running) Icons.Rounded.Stop else Icons.Rounded.PlayArrow,
                            contentDescription = null,
                            modifier = Modifier.size(18.dp)
                        )
                        Spacer(Modifier.width(4.dp))
                        Text(if (live.running) "Остановить" else "Включить", fontWeight = FontWeight.Bold)
                    }
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceEvenly
                ) {
                    Column(horizontalAlignment = Alignment.CenterHorizontally) {
                        Text("ЗАГРУЗКА", fontSize = 11.sp, color = NmColors.Muted)
                        Text("↓ ${fmtMbps(live.totalDownMbps)}", fontSize = 28.sp, fontWeight = FontWeight.ExtraBold, color = NmColors.Green)
                        Text("Мбит/с", fontSize = 11.sp, color = NmColors.Muted)
                    }
                    Column(horizontalAlignment = Alignment.CenterHorizontally) {
                        Text("ОТДАЧА", fontSize = 11.sp, color = NmColors.Muted)
                        Text("↑ ${fmtMbps(live.totalUpMbps)}", fontSize = 28.sp, fontWeight = FontWeight.ExtraBold, color = NmColors.Cyan)
                        Text("Мбит/с", fontSize = 11.sp, color = NmColors.Muted)
                    }
                }

                HorizontalDivider(color = NmColors.Border)

                // Instant VPN ON/OFF toggle right on Overview
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween
                ) {
                    Column(modifier = Modifier.weight(1f).padding(end = 10.dp)) {
                        Text("Шифрование через VPN", fontWeight = FontWeight.SemiBold, fontSize = 15.sp, color = NmColors.Text)
                        val activeServerName = settings.nodes.firstOrNull { it.id == settings.activeNodeId }?.name
                            ?: settings.nodes.firstOrNull()?.name
                            ?: if (settings.externalSocks.isNotBlank()) "Внешний SOCKS5" else "Ключ не выбран"
                        Text(
                            text = if (settings.vpnEnabled)
                                "Включён ($activeServerName) · трафик: ↓${fmtMbps(live.vpnDownMbps)} ↑${fmtMbps(live.vpnUpMbps)}"
                            else
                                "Выключен · чистое суммирование Wi-Fi + 4G",
                            fontSize = 12.sp,
                            color = if (settings.vpnEnabled) NmColors.Cyan else NmColors.Muted
                        )
                    }
                    Switch(
                        checked = settings.vpnEnabled,
                        onCheckedChange = { vm.setVpnEnabled(it) },
                        colors = SwitchDefaults.colors(checkedTrackColor = NmColors.Green)
                    )
                }
            }
        }

        // Strategy selector
        Surface(
            color = NmColors.Card,
            shape = RoundedCornerShape(16.dp),
            border = BorderStroke(1.dp, NmColors.Border)
        ) {
            Column(modifier = Modifier.fillMaxWidth().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Стратегия распределения", fontWeight = FontWeight.SemiBold, fontSize = 14.sp, color = NmColors.Text)
                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf(
                        "smart" to "⚡ Умное",
                        "max" to "🚀 Максимум",
                        "failover" to "🛡️ Резерв 4G"
                    ).forEach { (key, label) ->
                        val active = settings.strategy == key
                        FilterChip(
                            selected = active,
                            onClick = { vm.setStrategy(key) },
                            label = { Text(label, fontSize = 12.sp) },
                            modifier = Modifier.weight(1f),
                            colors = FilterChipDefaults.filterChipColors(
                                selectedContainerColor = NmColors.GreenDim,
                                selectedLabelColor = NmColors.Green
                            )
                        )
                    }
                }
            }
        }

        // Live 60s Multi-line Speed Chart
        Surface(
            color = NmColors.Card,
            shape = RoundedCornerShape(16.dp),
            border = BorderStroke(1.dp, NmColors.Border)
        ) {
            Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    Text("Нагрузка каналов (60 сек)", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        val lineColors = listOf(NmColors.Green, NmColors.Cyan, NmColors.Amber)
                        live.adapters.filter { it.enabled }.forEachIndexed { idx, a ->
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                Box(Modifier.size(8.dp).clip(CircleShape).background(lineColors[idx % lineColors.size]))
                                Text(a.alias.ifBlank { a.name }, fontSize = 11.sp, color = NmColors.Muted)
                            }
                        }
                    }
                }
                LiveSpeedChart(
                    adapters = live.adapters.filter { it.enabled },
                    history = history,
                    modifier = Modifier.fillMaxWidth().height(120.dp)
                )
            }
        }

        // Active Channels compact overview
        Surface(
            color = NmColors.Card,
            shape = RoundedCornerShape(16.dp),
            border = BorderStroke(1.dp, NmColors.Border)
        ) {
            Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Активные сети", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                if (live.adapters.isEmpty()) {
                    Text(
                        text = if (live.running) "Поиск Wi-Fi и 4G интерфейсов..." else "Нажмите «Включить», чтобы объединить Wi-Fi и мобильную сеть 4G",
                        fontSize = 13.sp,
                        color = NmColors.Muted
                    )
                } else {
                    live.adapters.forEach { a ->
                        Surface(
                            color = NmColors.Surface,
                            shape = RoundedCornerShape(12.dp),
                            border = BorderStroke(1.dp, NmColors.Border)
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(12.dp),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Column(modifier = Modifier.weight(1f)) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                        Text(
                                            text = (if (a.phone) "📱 " else "📶 ") + a.alias.ifBlank { a.name },
                                            fontWeight = FontWeight.SemiBold,
                                            fontSize = 14.sp
                                        )
                                        if (a.pingMs > 0) {
                                            Text(
                                                text = "${a.pingMs.toInt()} мс",
                                                fontSize = 11.sp,
                                                color = NmColors.Cyan,
                                                modifier = Modifier
                                                    .clip(RoundedCornerShape(6.dp))
                                                    .background(NmColors.CyanDim)
                                                    .padding(horizontal = 6.dp, vertical = 2.dp)
                                            )
                                        }
                                    }
                                    Text(
                                        text = "${a.isp.ifBlank { a.name }} · Доля: ${a.weightPct}% · ${fmtBytesRu(a.totalBytes)}",
                                        fontSize = 12.sp,
                                        color = NmColors.Muted
                                    )
                                }
                                Column(horizontalAlignment = Alignment.End) {
                                    Text("↓ ${fmtMbps(a.downMbps)}", color = NmColors.Green, fontWeight = FontWeight.Bold, fontSize = 13.sp)
                                    Text("↑ ${fmtMbps(a.upMbps)}", color = NmColors.Cyan, fontSize = 12.sp)
                                }
                            }
                        }
                    }
                }
            }
        }

        // Built-in 12-stream SpeedTest
        Surface(
            color = NmColors.Card,
            shape = RoundedCornerShape(16.dp),
            border = BorderStroke(1.dp, NmColors.Border)
        ) {
            Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text("Тест скорости (12 потоков)", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                        Text(
                            if (settings.vpnEnabled) "Режим: через VPN" else "Режим: напрямую (Wi-Fi + 4G)",
                            fontSize = 12.sp,
                            color = NmColors.Muted
                        )
                    }
                    Button(
                        onClick = {
                            val act = if (live.speedTest.running) "stop" else "start"
                            val mode = if (settings.vpnEnabled) "vpn" else "direct"
                            vm.runSpeedTest(act, mode)
                        },
                        enabled = live.running,
                        colors = ButtonDefaults.buttonColors(
                            containerColor = if (live.speedTest.running) NmColors.Red else NmColors.Cyan,
                            contentColor = Color(0xFF082F49)
                        ),
                        shape = RoundedCornerShape(10.dp)
                    ) {
                        Text(if (live.speedTest.running) "Стоп" else "Запустить", fontWeight = FontWeight.Bold)
                    }
                }
                if (live.speedTest.running || live.speedTest.completed) {
                    LinearProgressIndicator(
                        progress = { (live.speedTest.progressPct / 100.0).toFloat().coerceIn(0f, 1f) },
                        modifier = Modifier.fillMaxWidth().height(6.dp).clip(RoundedCornerShape(3.dp)),
                        color = NmColors.Green,
                        trackColor = NmColors.Surface
                    )
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                        Text("Текущая: ${fmtMbps(live.speedTest.currentMbps)} Мбит/с", fontSize = 12.sp, color = NmColors.Green)
                        Text("Пик: ${fmtMbps(live.speedTest.peakMbps)} Мбит/с", fontSize = 12.sp, color = NmColors.Cyan)
                        Text(String.format(Locale.US, "%.1f МБ", live.speedTest.totalMb), fontSize = 12.sp, color = NmColors.Muted)
                    }
                    if (live.speedTest.error.isNotBlank()) {
                        Text(live.speedTest.error, fontSize = 12.sp, color = NmColors.Red)
                    }
                }
            }
        }
    }
}

@Composable
private fun LiveSpeedChart(
    adapters: List<AdapterUi>,
    history: Map<String, List<Float>>,
    modifier: Modifier = Modifier
) {
    val lineColors = listOf(NmColors.Green, NmColors.Cyan, NmColors.Amber)
    Canvas(
        modifier = modifier
            .clip(RoundedCornerShape(10.dp))
            .background(NmColors.Surface)
            .padding(8.dp)
    ) {
        var maxVal = 10f
        adapters.forEach { a ->
            history[a.name]?.forEach { v -> if (v > maxVal) maxVal = v }
        }
        maxVal = (kotlin.math.ceil((maxVal / 10f).toDouble()) * 10f).toFloat().coerceAtLeast(10f)

        for (i in 0..3) {
            val y = size.height * i / 3f
            drawLine(
                color = Color.White.copy(alpha = 0.06f),
                start = Offset(0f, y),
                end = Offset(size.width, y),
                strokeWidth = 1f
            )
        }

        adapters.forEachIndexed { idx, a ->
            val pts = history[a.name] ?: return@forEachIndexed
            if (pts.size < 2) return@forEachIndexed
            val path = Path()
            pts.forEachIndexed { i, v ->
                val x = (i.toFloat() / (pts.size - 1).coerceAtLeast(1)) * size.width
                val y = size.height - (v / maxVal).coerceIn(0f, 1f) * size.height
                if (i == 0) path.moveTo(x, y) else path.lineTo(x, y)
            }
            drawPath(path, color = lineColors[idx % lineColors.size], style = Stroke(width = 4f))
        }
    }
}
