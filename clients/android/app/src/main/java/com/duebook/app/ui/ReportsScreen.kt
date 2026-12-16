package com.duebook.app.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontFamily
import com.duebook.app.data.AppUiState
import com.duebook.app.ui.components.EmptyState
import com.duebook.app.ui.components.Metric
import com.duebook.app.ui.components.SectionCard
import com.duebook.app.ui.theme.DuebookTheme
import com.duebook.app.ui.theme.DuebookTokens

@Composable
fun ReportsScreen(state: AppUiState, onRefresh: () -> Unit) {
    val palette = DuebookTheme.palette
    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(DuebookTokens.Space4),
        verticalArrangement = Arrangement.spacedBy(DuebookTokens.Space3)
    ) {
        item {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = "月度报表",
                        style = MaterialTheme.typography.titleLarge,
                        color = palette.textPrimary
                    )
                    Text(
                        text = "${state.month} · 金额以 ${state.baseCurrency} 计",
                        style = MaterialTheme.typography.labelSmall,
                        color = palette.textMuted
                    )
                }
                TextButton(onClick = onRefresh, modifier = Modifier.testTag("refresh_reports")) {
                    Text("刷新")
                }
            }
        }

        item {
            val summary = state.currentSummary()
            SectionCard {
                Text(
                    text = "本月收支",
                    style = MaterialTheme.typography.titleMedium,
                    color = palette.textPrimary
                )
                Row(horizontalArrangement = Arrangement.spacedBy(DuebookTokens.Space6)) {
                    Column(modifier = Modifier.weight(1f)) {
                        Metric("收入", state.money(summary.income_minor))
                    }
                    Column(modifier = Modifier.weight(1f)) {
                        Metric("支出", state.money(summary.expense_minor))
                    }
                    Column(modifier = Modifier.weight(1f)) {
                        Metric("结余", state.money(summary.net_minor))
                    }
                }
            }
        }

        item {
            SectionCard {
                Text(
                    text = "分类占比",
                    style = MaterialTheme.typography.titleMedium,
                    color = palette.textPrimary
                )
                if (state.categoryReport.isEmpty()) {
                    EmptyState("本月暂无支出")
                } else {
                    state.categoryReport.forEach { slice ->
                        val ratio = slice.ratio.toFloatOrNull()?.coerceIn(0f, 1f) ?: 0f
                        Column(verticalArrangement = Arrangement.spacedBy(DuebookTokens.Space1)) {
                            Row(modifier = Modifier.fillMaxWidth()) {
                                Text(
                                    text = slice.name,
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = palette.textPrimary,
                                    modifier = Modifier.weight(1f)
                                )
                                Text(
                                    text = state.money(slice.amount_minor),
                                    style = MaterialTheme.typography.bodyMedium,
                                    fontFamily = FontFamily.Monospace,
                                    color = palette.textSecondary
                                )
                            }
                            LinearProgressIndicator(
                                progress = { ratio },
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .testTag("category_ratio_${slice.category_id}"),
                                color = palette.accent,
                                trackColor = palette.surfaceSubtle
                            )
                        }
                    }
                }
            }
        }

        item {
            SectionCard {
                Text(
                    text = "未来订阅现金流",
                    style = MaterialTheme.typography.titleMedium,
                    color = palette.textPrimary
                )
                Text(
                    text = "月均摊 ${state.money(state.forecast.monthly_equivalent_minor)} · " +
                        "12 个月合计 ${state.money(state.forecast.total_committed_minor)}",
                    style = MaterialTheme.typography.labelSmall,
                    color = palette.textMuted
                )
            }
        }

        val upcoming = state.forecast.months.take(6)
        if (upcoming.isEmpty()) {
            item { EmptyState("暂无订阅预测") }
        } else {
            items(upcoming, key = { it.month }) { month ->
                SectionCard {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text(
                            text = month.month,
                            style = MaterialTheme.typography.bodyMedium,
                            color = palette.textPrimary,
                            modifier = Modifier.weight(1f)
                        )
                        Text(
                            text = state.money(month.committed_minor),
                            style = MaterialTheme.typography.titleMedium,
                            fontFamily = FontFamily.Monospace,
                            color = palette.textPrimary
                        )
                    }
                    if (month.trial_conversion_minor > 0) {
                        Text(
                            text = "其中试用转付费 ${state.money(month.trial_conversion_minor)}",
                            style = MaterialTheme.typography.labelSmall,
                            color = palette.warning
                        )
                    }
                }
            }
        }

        item {
            Text(
                text = "周期、汇率与预测口径均由服务端计算，客户端只渲染。",
                style = MaterialTheme.typography.labelSmall,
                color = palette.textMuted
            )
        }
    }
}
