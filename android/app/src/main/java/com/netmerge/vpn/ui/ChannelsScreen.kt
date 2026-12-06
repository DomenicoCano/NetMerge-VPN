package com.netmerge.vpn.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.netmerge.vpn.core.PersistedSettings

@Composable
fun ChannelsScreen(
    vm: NetMergeViewModel,
    settings: PersistedSettings,
    live: LiveUiState
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        Surface(
            color = NmColors.Card,
            shape = RoundedCornerShape(16.dp),
            border = BorderStroke(1.dp, NmColors.Border)
        ) {
            Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("Сетевые каналы (Wi-Fi + 4G/5G)", fontWeight = FontWeight.Bold, fontSize = 15.sp)
                Text(
                    "Приложение удерживает Wi-Fi и мобильную сеть 4G включёнными одновременно без Root. Задайте лимит ГБ, чтобы беречь мобильный трафик.",
                    fontSize = 12.sp,
                    color = NmColors.Muted
                )
            }
        }

        if (live.adapters.isEmpty()) {
            Surface(
                color = NmColors.Card,
                shape = RoundedCornerShape(14.dp),
                border = BorderStroke(1.dp, NmColors.Border)
            ) {
                Text(
                    text = if (live.running) "Адаптеры пока не обнаружены. Проверьте, включены ли Wi-Fi и передача данных (4G)."
                    else "Включите объединение на вкладке «Обзор», чтобы увидеть параметры Wi-Fi и 4G/5G.",
                    modifier = Modifier.fillMaxWidth().padding(16.dp),
                    fontSize = 13.sp,
                    color = NmColors.Muted
                )
            }
        } else {
            live.adapters.forEach { a ->
                Surface(
                    color = NmColors.Card,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, if (a.enabled) NmColors.Border else NmColors.Red.copy(alpha = 0.4f))
                ) {
                    Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = (if (a.phone) "📱 " else "📶 ") + a.alias.ifBlank { a.name },
                                    fontWeight = FontWeight.Bold,
                                    fontSize = 15.sp
                                )
                                Text(
                                    text = "${a.name} · ${a.isp} · ${if (a.capReached) "Лимит ГБ исчерпан" else a.state}",
                                    fontSize = 12.sp,
                                    color = if (a.capReached) NmColors.Amber else NmColors.Muted
                                )
                            }
                            Switch(
                                checked = a.enabled,
                                onCheckedChange = { vm.toggleNicEnabled(a.name, it) },
                                colors = SwitchDefaults.colors(checkedTrackColor = NmColors.Green)
                            )
                        }

                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                            Text("↓ ${fmtMbps(a.downMbps)} Мбит/с", color = NmColors.Green, fontWeight = FontWeight.SemiBold, fontSize = 13.sp)
                            Text("↑ ${fmtMbps(a.upMbps)} Мбит/с", color = NmColors.Cyan, fontSize = 13.sp)
                            Text("Потоков: ${a.active} (${a.weightPct}%)", color = NmColors.Muted, fontSize = 12.sp)
                        }

                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                            Text("Пинг: ${if (a.pingMs > 0) "${a.pingMs.toInt()} мс" else "—"}", fontSize = 12.sp, color = NmColors.Muted)
                            Text("Расход: ${fmtBytesRu(a.totalBytes)}", fontSize = 12.sp, color = NmColors.Muted)
                        }

                        // Data Cap GB selector
                        Text("Лимит трафика на сессию (ГБ)", fontSize = 12.sp, color = NmColors.Muted)
                        val curCap = settings.dataCapsGb[a.name] ?: 0.0
                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            listOf(0.0 to "Без лим.", 3.0 to "3 ГБ", 5.0 to "5 ГБ", 10.0 to "10 ГБ", 20.0 to "20 ГБ").forEach { (gb, label) ->
                                FilterChip(
                                    selected = kotlin.math.abs(curCap - gb) < 0.01,
                                    onClick = { vm.setNicDataCapGb(a.name, gb) },
                                    label = { Text(label, fontSize = 11.sp) }
                                )
                            }
                        }

                        // Speed Limit Mbps selector
                        Text("Ограничение скорости (Мбит/с)", fontSize = 12.sp, color = NmColors.Muted)
                        val curLim = settings.limitsMbps[a.name] ?: 0.0
                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            listOf(0.0 to "Без лим.", 10.0 to "10", 25.0 to "25", 50.0 to "50", 100.0 to "100").forEach { (mbps, label) ->
                                FilterChip(
                                    selected = kotlin.math.abs(curLim - mbps) < 0.01,
                                    onClick = { vm.setNicLimitMbps(a.name, mbps) },
                                    label = { Text(label, fontSize = 11.sp) }
                                )
                            }
                        }
                    }
                }
            }
        }

        // Additional Engine Options
        Surface(
            color = NmColors.Card,
            shape = RoundedCornerShape(16.dp),
            border = BorderStroke(1.dp, NmColors.Border)
        ) {
            Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("Дополнительно", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text("Игровой режим (анти-лаги UDP)", fontSize = 13.sp)
                        Text("Закрепляет игровой трафик на канале с наименьшим пингом", fontSize = 11.sp, color = NmColors.Muted)
                    }
                    Switch(
                        checked = settings.gameMode,
                        onCheckedChange = { vm.setGameMode(it) },
                        colors = SwitchDefaults.colors(checkedTrackColor = NmColors.Green)
                    )
                }
            }
        }
    }
}
