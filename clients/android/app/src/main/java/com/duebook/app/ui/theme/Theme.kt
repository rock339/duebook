package com.duebook.app.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * Native mirror of the Web --ds-* design variables (frontend-ui-spec.md).
 * Components must reference these tokens instead of hard-coded colors or spacing.
 */
object DuebookTokens {
    val Space1 = 4.dp
    val Space2 = 8.dp
    val Space3 = 12.dp
    val Space4 = 16.dp
    val Space6 = 24.dp
    val Space8 = 32.dp
    val Space10 = 40.dp
    val Space12 = 48.dp

    val Radius1 = 4.dp
    val Radius2 = 8.dp
    val Radius3 = 12.dp
    val Radius4 = 16.dp

    val BorderWidth = 1.dp
    val TouchTarget = 44.dp

    val FontCaption = 12.sp
    val FontBody = 14.sp
    val FontSubtitle = 16.sp
    val FontTitle = 20.sp
    val FontDisplay = 32.sp

    val LineCaption = 16.sp
    val LineBody = 20.sp
    val LineSubtitle = 24.sp
    val LineTitle = 28.sp
}

@Immutable
data class DuebookPalette(
    val isDark: Boolean,
    val bgBase: Color,
    val surface: Color,
    val surfaceSubtle: Color,
    val surfaceHover: Color,
    val textPrimary: Color,
    val textSecondary: Color,
    val textMuted: Color,
    val border: Color,
    val borderStrong: Color,
    val accent: Color,
    val accentSoft: Color,
    val danger: Color,
    val warning: Color,
    val success: Color
)

private val LightPalette = DuebookPalette(
    isDark = false,
    bgBase = Color(0xFFF6F7F9),
    surface = Color(0xFFFFFFFF),
    surfaceSubtle = Color(0xFFF9FAFB),
    surfaceHover = Color(0xFFF2F4F7),
    textPrimary = Color(0xFF171A1F),
    textSecondary = Color(0xFF5F6672),
    textMuted = Color(0xFF8A919D),
    border = Color(0xFFE3E6EA),
    borderStrong = Color(0xFFD4D8DE),
    accent = Color(0xFF1688F8),
    accentSoft = Color(0xFFEAF4FF),
    danger = Color(0xFFB42318),
    warning = Color(0xFFB54708),
    success = Color(0xFF177245)
)

private val DarkPalette = DuebookPalette(
    isDark = true,
    bgBase = Color(0xFF121418),
    surface = Color(0xFF1B1E24),
    surfaceSubtle = Color(0xFF252931),
    surfaceHover = Color(0xFF2B3038),
    textPrimary = Color(0xFFE6E8EC),
    textSecondary = Color(0xFFAEB4BE),
    textMuted = Color(0xFF8A919D),
    border = Color(0xFF2B3038),
    borderStrong = Color(0xFF363C46),
    accent = Color(0xFF3A9AFF),
    accentSoft = Color(0xFF142A41),
    danger = Color(0xFFF97066),
    warning = Color(0xFFFDB022),
    success = Color(0xFF75E0A7)
)

val LocalDuebookPalette = staticCompositionLocalOf { LightPalette }

object DuebookTheme {
    val palette: DuebookPalette
        @Composable
        @ReadOnlyComposable
        get() = LocalDuebookPalette.current
}

private val DuebookTypography = Typography(
    displaySmall = TextStyle(fontSize = DuebookTokens.FontDisplay, lineHeight = 40.sp, fontWeight = FontWeight.SemiBold),
    titleLarge = TextStyle(fontSize = DuebookTokens.FontTitle, lineHeight = DuebookTokens.LineTitle, fontWeight = FontWeight.SemiBold),
    titleMedium = TextStyle(fontSize = DuebookTokens.FontSubtitle, lineHeight = DuebookTokens.LineSubtitle, fontWeight = FontWeight.Medium),
    bodyLarge = TextStyle(fontSize = DuebookTokens.FontSubtitle, lineHeight = DuebookTokens.LineSubtitle),
    bodyMedium = TextStyle(fontSize = DuebookTokens.FontBody, lineHeight = DuebookTokens.LineBody),
    labelSmall = TextStyle(fontSize = DuebookTokens.FontCaption, lineHeight = DuebookTokens.LineCaption)
)

@Composable
fun DuebookTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    content: @Composable () -> Unit
) {
    val palette = if (darkTheme) DarkPalette else LightPalette
    val scheme = if (darkTheme) {
        darkColorScheme(
            primary = palette.accent,
            onPrimary = Color(0xFFFFFFFF),
            primaryContainer = palette.accentSoft,
            onPrimaryContainer = palette.textPrimary,
            background = palette.bgBase,
            onBackground = palette.textPrimary,
            surface = palette.surface,
            onSurface = palette.textPrimary,
            surfaceVariant = palette.surfaceSubtle,
            onSurfaceVariant = palette.textSecondary,
            outline = palette.border,
            outlineVariant = palette.borderStrong,
            error = palette.danger
        )
    } else {
        lightColorScheme(
            primary = palette.accent,
            onPrimary = Color(0xFFFFFFFF),
            primaryContainer = palette.accentSoft,
            onPrimaryContainer = palette.textPrimary,
            background = palette.bgBase,
            onBackground = palette.textPrimary,
            surface = palette.surface,
            onSurface = palette.textPrimary,
            surfaceVariant = palette.surfaceSubtle,
            onSurfaceVariant = palette.textSecondary,
            outline = palette.border,
            outlineVariant = palette.borderStrong,
            error = palette.danger
        )
    }
    CompositionLocalProvider(LocalDuebookPalette provides palette) {
        MaterialTheme(
            colorScheme = scheme,
            typography = DuebookTypography,
            content = content
        )
    }
}
