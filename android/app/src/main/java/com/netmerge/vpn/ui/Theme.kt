package com.netmerge.vpn.ui

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

object NmColors {
    val Bg = Color(0xFF0B1120)
    val Surface = Color(0xFF111A2E)
    val Card = Color(0xFF16223A)
    val CardAlt = Color(0xFF1C2B47)
    val Border = Color(0xFF263859)
    val Green = Color(0xFF10B981)
    val GreenDim = Color(0xFF064E3B)
    val Cyan = Color(0xFF38BDF8)
    val CyanDim = Color(0xFF0C4A6E)
    val Amber = Color(0xFFF59E0B)
    val Red = Color(0xFFEF4444)
    val Text = Color(0xFFF1F5F9)
    val Muted = Color(0xFF94A3B8)
}

private val DarkScheme = darkColorScheme(
    primary = NmColors.Green,
    onPrimary = Color(0xFF042F2E),
    secondary = NmColors.Cyan,
    onSecondary = Color(0xFF082F49),
    background = NmColors.Bg,
    onBackground = NmColors.Text,
    surface = NmColors.Surface,
    onSurface = NmColors.Text,
    surfaceVariant = NmColors.Card,
    onSurfaceVariant = NmColors.Muted,
    outline = NmColors.Border,
    error = NmColors.Red
)

@Composable
fun NetMergeTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = DarkScheme,
        content = content
    )
}
