package com.netmerge.vpn.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.graphics.drawable.toBitmap
import com.netmerge.vpn.core.AppBypassMode
import com.netmerge.vpn.core.PersistedSettings

@Composable
fun BypassAppsScreen(
    vm: NetMergeViewModel,
    settings: PersistedSettings,
    apps: List<InstalledAppItem>,
    loading: Boolean,
    demoMode: Boolean = false
) {
    LaunchedEffect(demoMode) {
        if (!demoMode) vm.loadInstalledAppsIfNeeded()
    }

    var query by remember { mutableStateOf("") }
    var showSystem by remember { mutableStateOf(false) }

    val filtered = remember(apps, settings.appModes, query, showSystem) {
        val q = query.trim().lowercase()
        apps.filter { app ->
            val mode = settings.appModes[app.packageName] ?: AppBypassMode.VIA_VPN
            val passesSystem = showSystem || !app.isSystem || mode != AppBypassMode.VIA_VPN
            val passesSearch = q.isEmpty() || app.label.lowercase().contains(q) || app.packageName.lowercase().contains(q)
            passesSystem && passesSearch
        }.sortedWith(
            compareByDescending<InstalledAppItem> { (settings.appModes[it.packageName] ?: AppBypassMode.VIA_VPN) != AppBypassMode.VIA_VPN }
                .thenBy { it.label.lowercase() }
        )
    }

    Column(
        modifier = Modifier.fillMaxSize().padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        Surface(
            color = NmColors.Card,
            shape = RoundedCornerShape(16.dp),
            border = BorderStroke(1.dp, NmColors.Border)
        ) {
            Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("Раздельное туннелирование (Мимо VPN)", fontWeight = FontWeight.Bold, fontSize = 15.sp)
                Text(
                    "• Мимо VPN (Wi-Fi+4G): трафик приложения идёт напрямую мимо VPN, но суммирует скорость Wi-Fi и 4G.\n• Вне TUN: приложение полностью исключено из VPN-адаптера Android (подходит для строгих банков).",
                    fontSize = 12.sp,
                    color = NmColors.Muted
                )
            }
        }

        Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(
                value = query,
                onValueChange = { query = it },
                placeholder = { Text("Поиск приложения...", fontSize = 13.sp) },
                leadingIcon = { Icon(Icons.Rounded.Search, contentDescription = null) },
                singleLine = true,
                modifier = Modifier.weight(1f)
            )
            FilterChip(
                selected = showSystem,
                onClick = { showSystem = !showSystem },
                label = { Text("Системные", fontSize = 11.sp) }
            )
        }

        if (loading) {
            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(color = NmColors.Green)
            }
        } else {
            LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.weight(1f)) {
                items(filtered, key = { it.packageName }) { app ->
                    val mode = settings.appModes[app.packageName] ?: AppBypassMode.VIA_VPN
                    val bmp = remember(app.packageName) {
                        runCatching { app.icon?.toBitmap(72, 72)?.asImageBitmap() }.getOrNull()
                    }
                    Surface(
                        color = NmColors.Card,
                        shape = RoundedCornerShape(14.dp),
                        border = BorderStroke(1.dp, if (mode == AppBypassMode.VIA_VPN) NmColors.Border else NmColors.Cyan.copy(alpha = 0.6f))
                    ) {
                        Column(modifier = Modifier.fillMaxWidth().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                if (bmp != null) {
                                    Image(bitmap = bmp, contentDescription = null, modifier = Modifier.size(36.dp))
                                }
                                Column(modifier = Modifier.weight(1f)) {
                                    Text(app.label, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                    Text(app.packageName, fontSize = 11.sp, color = NmColors.Muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                }
                            }
                            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                listOf(
                                    AppBypassMode.VIA_VPN to "Через VPN",
                                    AppBypassMode.BYPASS_ACCEL to "Мимо VPN (Wi-Fi+4G)",
                                    AppBypassMode.EXCLUDE_TUN to "Вне TUN"
                                ).forEach { (m, label) ->
                                    FilterChip(
                                        selected = mode == m,
                                        onClick = { vm.setAppBypassMode(app.packageName, m) },
                                        label = { Text(label, fontSize = 10.sp) }
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
