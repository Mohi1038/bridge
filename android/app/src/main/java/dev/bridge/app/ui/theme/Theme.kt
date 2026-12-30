package dev.bridge.app.ui.theme

import android.app.Activity
import android.os.Build
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import androidx.core.view.WindowCompat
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

@Immutable
data class BridgePalette(
    val background: Color,
    val surface: Color,
    val elevated: Color,
    val border: Color,
    val textPrimary: Color,
    val textSecondary: Color,
    val success: Color,
    val warning: Color,
    val danger: Color,
)

val DarkBridgePalette = BridgePalette(
    background = Color(0xFF090909),
    surface = Color(0xFF151515),
    elevated = Color(0xFF1C1C1C),
    border = Color(0xFF292929),
    textPrimary = Color(0xFFF5F5F5),
    textSecondary = Color(0xFF999999),
    success = Color(0xFF2E9E6B),
    warning = Color(0xFFD4943A),
    danger = Color(0xFFC85A5A),
)

val LightBridgePalette = BridgePalette(
    background = Color(0xFFF7F7F7),
    surface = Color(0xFFFFFFFF),
    elevated = Color(0xFFEFEFEF),
    border = Color(0xFFDCDCDC),
    textPrimary = Color(0xFF111111),
    textSecondary = Color(0xFF595959),
    success = Color(0xFF1E7A4E),
    warning = Color(0xFFA66C1C),
    danger = Color(0xFFA83C3C),
)

val LocalBridgePalette = staticCompositionLocalOf { DarkBridgePalette }

object BridgeColors {
    val Background: Color
        @Composable @ReadOnlyComposable get() = LocalBridgePalette.current.background
    val Surface: Color
        @Composable @ReadOnlyComposable get() = LocalBridgePalette.current.surface
    val Elevated: Color
        @Composable @ReadOnlyComposable get() = LocalBridgePalette.current.elevated
    val Border: Color
        @Composable @ReadOnlyComposable get() = LocalBridgePalette.current.border
    val TextPrimary: Color
        @Composable @ReadOnlyComposable get() = LocalBridgePalette.current.textPrimary
    val TextSecondary: Color
        @Composable @ReadOnlyComposable get() = LocalBridgePalette.current.textSecondary
    val Success: Color
        @Composable @ReadOnlyComposable get() = LocalBridgePalette.current.success
    val Warning: Color
        @Composable @ReadOnlyComposable get() = LocalBridgePalette.current.warning
    val Danger: Color
        @Composable @ReadOnlyComposable get() = LocalBridgePalette.current.danger
}

private val ObsidianScheme = darkColorScheme(
    primary = DarkBridgePalette.textPrimary,
    onPrimary = DarkBridgePalette.background,
    secondary = DarkBridgePalette.success,
    background = DarkBridgePalette.background,
    onBackground = DarkBridgePalette.textPrimary,
    surface = DarkBridgePalette.surface,
    onSurface = DarkBridgePalette.textPrimary,
    surfaceVariant = DarkBridgePalette.elevated,
    onSurfaceVariant = DarkBridgePalette.textSecondary,
    outline = DarkBridgePalette.border,
    error = DarkBridgePalette.danger,
)

private val DaylightScheme = lightColorScheme(
    primary = LightBridgePalette.textPrimary,
    onPrimary = LightBridgePalette.surface,
    secondary = LightBridgePalette.success,
    background = LightBridgePalette.background,
    onBackground = LightBridgePalette.textPrimary,
    surface = LightBridgePalette.surface,
    onSurface = LightBridgePalette.textPrimary,
    surfaceVariant = LightBridgePalette.elevated,
    onSurfaceVariant = LightBridgePalette.textSecondary,
    outline = LightBridgePalette.border,
    error = LightBridgePalette.danger,
)

@Composable
fun BridgeTheme(
    themeMode: String = "system",
    content: @Composable () -> Unit,
) {
    val isDark = when (themeMode) {
        "light" -> false
        "dark" -> true
        else -> isSystemInDarkTheme()
    }
    val palette = if (isDark) DarkBridgePalette else LightBridgePalette
    val colorScheme = if (isDark) ObsidianScheme else DaylightScheme

    val view = LocalView.current
    if (!view.isInEditMode) {
        SideEffect {
            val window = (view.context as? Activity)?.window ?: return@SideEffect
            val controller = WindowCompat.getInsetsController(window, view)
            controller.isAppearanceLightStatusBars = !isDark
            controller.isAppearanceLightNavigationBars = !isDark
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.VANILLA_ICE_CREAM) {
                @Suppress("DEPRECATION")
                window.statusBarColor = palette.background.toArgb()
                @Suppress("DEPRECATION")
                window.navigationBarColor = palette.surface.toArgb()
            }
        }
    }

    CompositionLocalProvider(LocalBridgePalette provides palette) {
        MaterialTheme(
            colorScheme = colorScheme,
            typography = BridgeTypography,
            content = content,
        )
    }
}
