package com.duebook.app.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.duebook.app.ui.theme.DuebookTheme
import com.duebook.app.ui.theme.DuebookTokens

@Composable
fun SectionCard(
    modifier: Modifier = Modifier,
    content: @Composable ColumnScope.() -> Unit
) {
    val palette = DuebookTheme.palette
    val shape = RoundedCornerShape(DuebookTokens.Radius2)
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = shape,
        colors = CardDefaults.cardColors(containerColor = palette.surface),
        elevation = CardDefaults.cardElevation(
            defaultElevation = if (palette.isDark) 0.dp else DuebookTokens.BorderWidth
        ),
        border = if (palette.isDark) BorderStroke(DuebookTokens.BorderWidth, palette.border) else null
    ) {
        Column(
            modifier = Modifier.padding(DuebookTokens.Space4),
            verticalArrangement = Arrangement.spacedBy(DuebookTokens.Space3),
            content = content
        )
    }
}

@Composable
fun Metric(label: String, value: String, meta: String = "") {
    val palette = DuebookTheme.palette
    Column(verticalArrangement = Arrangement.spacedBy(DuebookTokens.Space1)) {
        Text(
            text = label,
            style = MaterialTheme.typography.labelSmall,
            color = palette.textSecondary
        )
        Text(
            text = value,
            style = MaterialTheme.typography.titleLarge,
            fontFamily = FontFamily.Monospace,
            color = palette.textPrimary
        )
        if (meta.isNotBlank()) {
            Text(
                text = meta,
                style = MaterialTheme.typography.labelSmall,
                color = palette.textMuted
            )
        }
    }
}

@Composable
fun EmptyState(text: String) {
    Text(
        text = text,
        style = MaterialTheme.typography.bodyMedium,
        color = DuebookTheme.palette.textMuted,
        modifier = Modifier.padding(vertical = DuebookTokens.Space6)
    )
}

@Composable
fun Banner(
    text: String,
    tone: BannerTone = BannerTone.Info,
    modifier: Modifier = Modifier
) {
    val palette = DuebookTheme.palette
    val color = when (tone) {
        BannerTone.Info -> palette.accent
        BannerTone.Success -> palette.success
        BannerTone.Error -> palette.danger
    }
    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = DuebookTokens.Space4, vertical = DuebookTokens.Space2),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Text(
            text = text,
            style = MaterialTheme.typography.bodyMedium,
            color = color,
            fontWeight = FontWeight.Medium
        )
    }
}

enum class BannerTone { Info, Success, Error }

@Composable
fun VerticalGap(height: androidx.compose.ui.unit.Dp = DuebookTokens.Space3) {
    Spacer(modifier = Modifier.height(height))
}
