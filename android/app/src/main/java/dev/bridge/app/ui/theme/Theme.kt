package dev.bridge.app.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

object BridgeColors {
    val Background = Color(0xFF090909)
    val Surface = Color(0xFF151515)
    val Elevated = Color(0xFF1C1C1C)
    val Border = Color(0xFF292929)
    val TextPrimary = Color(0xFFF5F5F5)
    val TextSecondary = Color(0xFF999999)
    val Success = Color(0xFF2E9E6B)
    val Warning = Color(0xFFD4943A)
    val Danger = Color(0xFFC85A5A)
}

private val ObsidianScheme = darkColorScheme(
    primary = BridgeColors.TextPrimary,
    onPrimary = BridgeColors.Background,
    secondary = BridgeColors.Success,
    background = BridgeColors.Background,
    onBackground = BridgeColors.TextPrimary,
    surface = BridgeColors.Surface,
    onSurface = BridgeColors.TextPrimary,
    surfaceVariant = BridgeColors.Elevated,
    onSurfaceVariant = BridgeColors.TextSecondary,
    outline = BridgeColors.Border,
    error = BridgeColors.Danger,
)

@Composable
fun BridgeTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = ObsidianScheme,
        content = content
    )
}
