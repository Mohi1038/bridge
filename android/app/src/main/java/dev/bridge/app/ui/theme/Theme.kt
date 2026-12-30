package dev.bridge.app.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import dev.bridge.app.R

val BridgeFontSans = FontFamily(
    Font(R.font.inter_regular, FontWeight.Normal),
    Font(R.font.inter_medium, FontWeight.Medium),
    Font(R.font.inter_semibold, FontWeight.SemiBold),
    Font(R.font.inter_bold, FontWeight.Bold),
)

val BridgeFontMono = FontFamily(
    Font(R.font.jetbrains_mono_regular, FontWeight.Normal),
    Font(R.font.jetbrains_mono_medium, FontWeight.Medium),
    Font(R.font.jetbrains_mono_semibold, FontWeight.SemiBold),
)

val BridgeTypography = Typography(
    displayLarge = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.SemiBold, fontSize = 32.sp, lineHeight = 38.sp, letterSpacing = (-0.5).sp),
    headlineLarge = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.SemiBold, fontSize = 24.sp, lineHeight = 30.sp, letterSpacing = (-0.3).sp),
    headlineMedium = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.SemiBold, fontSize = 20.sp, lineHeight = 26.sp, letterSpacing = (-0.2).sp),
    headlineSmall = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.SemiBold, fontSize = 18.sp, lineHeight = 24.sp, letterSpacing = (-0.15).sp),
    titleLarge = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.SemiBold, fontSize = 17.sp, lineHeight = 22.sp, letterSpacing = (-0.1).sp),
    titleMedium = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.Medium, fontSize = 15.sp, lineHeight = 20.sp),
    titleSmall = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.Medium, fontSize = 13.sp, lineHeight = 18.sp),
    bodyLarge = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.Normal, fontSize = 15.sp, lineHeight = 22.sp),
    bodyMedium = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.Normal, fontSize = 13.sp, lineHeight = 19.sp),
    bodySmall = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.Normal, fontSize = 11.sp, lineHeight = 16.sp),
    labelLarge = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.SemiBold, fontSize = 13.sp, lineHeight = 18.sp),
    labelMedium = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.Medium, fontSize = 11.sp, lineHeight = 15.sp, letterSpacing = 0.2.sp),
    labelSmall = TextStyle(fontFamily = BridgeFontSans, fontWeight = FontWeight.Medium, fontSize = 10.sp, lineHeight = 14.sp, letterSpacing = 0.4.sp),
)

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
        typography = BridgeTypography,
        content = content,
    )
}
