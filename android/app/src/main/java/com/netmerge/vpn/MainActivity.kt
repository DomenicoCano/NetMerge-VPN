package com.netmerge.vpn

import android.Manifest
import android.app.Activity
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.viewModels
import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import com.netmerge.vpn.ui.*

private enum class NavTab(val label: String, val icon: ImageVector) {
    OVERVIEW("Обзор", Icons.Rounded.Bolt),
    VPN("VPN", Icons.Rounded.VpnKey),
    CHANNELS("Каналы", Icons.Rounded.Wifi),
    BYPASS("Мимо VPN", Icons.Rounded.Apps)
}

class MainActivity : ComponentActivity() {
    private val vm: NetMergeViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()

        val demoShot = intent?.getStringExtra("nm_demo_shot")?.trim().orEmpty()
        val isDemo = demoShot.isNotEmpty()
        val initialTab = when (demoShot.lowercase()) {
            "vpn" -> NavTab.VPN
            "channels" -> NavTab.CHANNELS
            "bypass" -> NavTab.BYPASS
            else -> NavTab.OVERVIEW
        }

        setContent {
            NetMergeTheme {
                val rawSettings by vm.settings.collectAsState()
                val rawLive by vm.live.collectAsState()
                val rawHistory by vm.chartHistory.collectAsState()
                val rawApps by vm.installedApps.collectAsState()
                val appsLoading by vm.appsLoading.collectAsState()
                val busyMsg by vm.busyMsg.collectAsState()
                val toastMsg by vm.toastMsg.collectAsState()

                val settings = if (isDemo) DemoData.settings else rawSettings
                val live = if (isDemo) DemoData.live else rawLive
                val history = if (isDemo) DemoData.chartHistory else rawHistory
                val apps = if (isDemo) DemoData.demoApps else rawApps

                val snackbarHostState = remember { SnackbarHostState() }
                var selectedTab by remember(demoShot) { mutableStateOf(initialTab) }

                val vpnPermissionLauncher = rememberLauncherForActivityResult(
                    ActivityResultContracts.StartActivityForResult()
                ) { res ->
                    if (res.resultCode == Activity.RESULT_OK) {
                        vm.onVpnPermissionGranted()
                    }
                }

                val notifPermissionLauncher = rememberLauncherForActivityResult(
                    ActivityResultContracts.RequestPermission()
                ) { }

                LaunchedEffect(isDemo) {
                    if (!isDemo && Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                        val granted = ContextCompat.checkSelfPermission(
                            this@MainActivity,
                            Manifest.permission.POST_NOTIFICATIONS
                        ) == PackageManager.PERMISSION_GRANTED
                        if (!granted) {
                            notifPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                        }
                    }
                }

                LaunchedEffect(toastMsg) {
                    val msg = toastMsg
                    if (!msg.isNullOrBlank()) {
                        snackbarHostState.showSnackbar(msg)
                        vm.clearToast()
                    }
                }

                Scaffold(
                    containerColor = NmColors.Bg,
                    snackbarHost = { SnackbarHost(snackbarHostState) },
                    topBar = {
                        @OptIn(ExperimentalMaterial3Api::class)
                        TopAppBar(
                            title = {
                                Text("NetMerge VPN", fontWeight = FontWeight.Bold, fontSize = 18.sp)
                            },
                            colors = TopAppBarDefaults.topAppBarColors(
                                containerColor = NmColors.Surface,
                                titleContentColor = NmColors.Text
                            )
                        )
                    },
                    bottomBar = {
                        NavigationBar(containerColor = NmColors.Surface) {
                            NavTab.entries.forEach { tab ->
                                NavigationBarItem(
                                    selected = selectedTab == tab,
                                    onClick = { selectedTab = tab },
                                    icon = { Icon(tab.icon, contentDescription = tab.label) },
                                    label = { Text(tab.label, fontSize = 11.sp) },
                                    colors = NavigationBarItemDefaults.colors(
                                        selectedIconColor = NmColors.Green,
                                        selectedTextColor = NmColors.Green,
                                        indicatorColor = NmColors.GreenDim,
                                        unselectedIconColor = NmColors.Muted,
                                        unselectedTextColor = NmColors.Muted
                                    )
                                )
                            }
                        }
                    }
                ) { innerPadding ->
                    Box(modifier = Modifier.fillMaxSize().padding(innerPadding)) {
                        when (selectedTab) {
                            NavTab.OVERVIEW -> OverviewScreen(
                                vm = vm,
                                settings = settings,
                                live = live,
                                history = history,
                                onNeedVpnPermission = { vpnPermissionLauncher.launch(it) },
                                demoMode = isDemo
                            )
                            NavTab.VPN -> VpnScreen(
                                vm = vm,
                                settings = settings,
                                live = live,
                                busyMsg = busyMsg
                            )
                            NavTab.CHANNELS -> ChannelsScreen(
                                vm = vm,
                                settings = settings,
                                live = live
                            )
                            NavTab.BYPASS -> BypassAppsScreen(
                                vm = vm,
                                settings = settings,
                                apps = apps,
                                loading = if (isDemo) false else appsLoading,
                                demoMode = isDemo
                            )
                        }
                    }
                }
            }
        }
    }
}
