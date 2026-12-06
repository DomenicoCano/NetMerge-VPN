package com.netmerge.vpn.ui

import android.content.ClipboardManager
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.netmerge.vpn.core.PersistedSettings

@Composable
fun VpnScreen(
    vm: NetMergeViewModel,
    settings: PersistedSettings,
    live: LiveUiState,
    busyMsg: String?
) {
    val ctx = LocalContext.current
    var showSubDialog by remember { mutableStateOf(false) }
    var subInput by remember(settings.subscriptionUrl) { mutableStateOf(settings.subscriptionUrl) }
    var extInput by remember(settings.externalSocks) { mutableStateOf(settings.externalSocks) }

    Column(
        modifier = Modifier.fillMaxSize().padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        // VPN Controls card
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
                        Text("Встроенный VPN (Xray Core)", fontWeight = FontWeight.Bold, fontSize = 15.sp)
                        Text(
                            "VLESS Reality · Trojan · Shadowsocks · VMess · Подписки",
                            fontSize = 12.sp,
                            color = NmColors.Muted
                        )
                    }
                    Switch(
                        checked = settings.vpnEnabled,
                        onCheckedChange = { vm.setVpnEnabled(it) },
                        colors = SwitchDefaults.colors(checkedTrackColor = NmColors.Green)
                    )
                }

                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(
                        onClick = {
                            val cm = ctx.getSystemService(ClipboardManager::class.java)
                            val clip = cm?.primaryClip?.getItemAt(0)?.coerceToText(ctx)?.toString().orEmpty()
                            vm.importClipboardText(clip)
                        },
                        modifier = Modifier.weight(1f),
                        colors = ButtonDefaults.buttonColors(containerColor = NmColors.Green, contentColor = Color(0xFF042F2E)),
                        shape = RoundedCornerShape(10.dp)
                    ) {
                        Icon(Icons.Rounded.ContentPaste, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(4.dp))
                        Text("Из буфера", fontSize = 12.sp, fontWeight = FontWeight.Bold)
                    }

                    OutlinedButton(
                        onClick = { showSubDialog = true },
                        modifier = Modifier.weight(1f),
                        shape = RoundedCornerShape(10.dp)
                    ) {
                        Icon(Icons.Rounded.Link, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(4.dp))
                        Text("Подписка", fontSize = 12.sp)
                    }

                    IconButton(
                        onClick = { vm.pingAllNodes() },
                        enabled = settings.nodes.isNotEmpty()
                    ) {
                        Icon(Icons.Rounded.NetworkPing, contentDescription = "Пинг серверов", tint = NmColors.Cyan)
                    }
                }

                if (busyMsg != null) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = NmColors.Cyan)
                        Text(busyMsg, fontSize = 12.sp, color = NmColors.Cyan)
                    }
                }

                HorizontalDivider(color = NmColors.Border)

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Column(modifier = Modifier.weight(1f).padding(end = 8.dp)) {
                        Text("Kill Switch при сбое VPN", fontSize = 13.sp, fontWeight = FontWeight.Medium)
                        Text("Блокировать обычный трафик, если VPN включён, но сервер недоступен", fontSize = 11.sp, color = NmColors.Muted)
                    }
                    Switch(
                        checked = settings.killSwitch,
                        onCheckedChange = { vm.setKillSwitch(it) },
                        colors = SwitchDefaults.colors(checkedTrackColor = NmColors.Green)
                    )
                }

                OutlinedTextField(
                    value = extInput,
                    onValueChange = { extInput = it },
                    label = { Text("Или внешний локальный SOCKS5 (опц.)", fontSize = 12.sp) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                    trailingIcon = {
                        TextButton(onClick = { vm.setExternalSocks(extInput) }) {
                            Text("OK", color = NmColors.Green, fontSize = 12.sp)
                        }
                    }
                )
            }
        }

        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            Text("Серверы (${settings.nodes.size})", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
            if (settings.subscriptionUrl.isNotBlank()) {
                TextButton(onClick = { vm.fetchSubscription(settings.subscriptionUrl) }) {
                    Icon(Icons.Rounded.Refresh, contentDescription = null, modifier = Modifier.size(15.dp))
                    Spacer(Modifier.width(4.dp))
                    Text("Обновить подписку", fontSize = 12.sp)
                }
            }
        }

        if (settings.nodes.isEmpty()) {
            Surface(
                color = NmColors.Card,
                shape = RoundedCornerShape(14.dp),
                border = BorderStroke(1.dp, NmColors.Border)
            ) {
                Column(modifier = Modifier.fillMaxWidth().padding(20.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    Text("Серверы ещё не добавлены", fontWeight = FontWeight.Medium, fontSize = 14.sp)
                    Spacer(Modifier.height(4.dp))
                    Text(
                        "Скопируйте ключ (vless://, trojan://, ss://, vmess://) или ссылку подписки и нажмите «Из буфера»",
                        fontSize = 12.sp,
                        color = NmColors.Muted
                    )
                }
            }
        } else {
            LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.weight(1f)) {
                items(settings.nodes, key = { it.id }) { node ->
                    val selected = settings.activeNodeId == node.id && settings.externalSocks.isBlank()
                    Surface(
                        color = if (selected) NmColors.CardAlt else NmColors.Card,
                        shape = RoundedCornerShape(14.dp),
                        border = BorderStroke(1.dp, if (selected) NmColors.Green else NmColors.Border),
                        modifier = Modifier.fillMaxWidth().clickable { vm.selectNode(node.id) }
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(12.dp),
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            RadioButton(selected = selected, onClick = { vm.selectNode(node.id) })
                            Column(modifier = Modifier.weight(1f).padding(horizontal = 6.dp)) {
                                Text(node.name, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text("${node.protocol} · ${node.summary}", fontSize = 11.sp, color = NmColors.Muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                            if (node.pingMs != 0) {
                                Text(
                                    text = if (node.pingMs > 0) "${node.pingMs} мс" else "Таймаут",
                                    fontSize = 11.sp,
                                    color = if (node.pingMs > 0) NmColors.Green else NmColors.Red,
                                    modifier = Modifier.padding(end = 4.dp)
                                )
                            }
                            IconButton(onClick = { vm.deleteNode(node.id) }) {
                                Icon(Icons.Rounded.DeleteOutline, contentDescription = "Удалить", tint = NmColors.Muted, modifier = Modifier.size(18.dp))
                            }
                        }
                    }
                }
            }
        }
    }

    if (showSubDialog) {
        AlertDialog(
            onDismissRequest = { showSubDialog = false },
            containerColor = NmColors.Card,
            title = { Text("Ссылка на подписку или ключ") },
            text = {
                OutlinedTextField(
                    value = subInput,
                    onValueChange = { subInput = it },
                    label = { Text("https://... или vless://...") },
                    singleLine = false,
                    maxLines = 4,
                    modifier = Modifier.fillMaxWidth()
                )
            },
            confirmButton = {
                Button(onClick = {
                    showSubDialog = false
                    vm.importClipboardText(subInput)
                }) {
                    Text("Загрузить")
                }
            },
            dismissButton = {
                TextButton(onClick = { showSubDialog = false }) { Text("Отмена") }
            }
        )
    }
}
