package com.duebook.app.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontFamily
import com.duebook.app.data.AppUiState
import com.duebook.app.data.Subscription
import com.duebook.app.ui.components.EmptyState
import com.duebook.app.ui.components.Metric
import com.duebook.app.ui.components.SectionCard
import com.duebook.app.ui.theme.DuebookTheme
import com.duebook.app.ui.theme.DuebookTokens

@Composable
fun SubscriptionsScreen(state: AppUiState, onRefresh: () -> Unit) {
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
                        text = "订阅",
                        style = MaterialTheme.typography.titleLarge,
                        color = DuebookTheme.palette.textPrimary
                    )
                    Text(
                        text = "周期、价格与扣费日均由服务端计算",
                        style = MaterialTheme.typography.labelSmall,
                        color = DuebookTheme.palette.textMuted
                    )
                }
                TextButton(onClick = onRefresh, modifier = Modifier.testTag("refresh_subscriptions")) {
                    Text("刷新")
                }
            }
        }

        item {
            SectionCard {
                Row(horizontalArrangement = Arrangement.spacedBy(DuebookTokens.Space6)) {
                    Column(modifier = Modifier.weight(1f)) {
                        Metric(
                            label = "月均摊",
                            value = state.money(state.forecast.monthly_equivalent_minor)
                        )
                    }
                    Column(modifier = Modifier.weight(1f)) {
                        Metric(
                            label = "未来 12 个月",
                            value = state.money(state.forecast.total_committed_minor)
                        )
                    }
                    Column(modifier = Modifier.weight(1f)) {
                        Metric(label = "订阅数", value = state.subscriptions.size.toString())
                    }
                }
                if (state.forecast.assumption.isNotBlank()) {
                    Text(
                        text = state.forecast.assumption,
                        style = MaterialTheme.typography.labelSmall,
                        color = DuebookTheme.palette.textMuted
                    )
                }
            }
        }

        if (state.subscriptions.isEmpty()) {
            item { EmptyState("还没有订阅，可在 Web 端添加") }
        } else {
            items(state.subscriptions, key = { it.id }) { subscription ->
                SubscriptionRow(state, subscription)
            }
        }
    }
}

@Composable
private fun SubscriptionRow(state: AppUiState, subscription: Subscription) {
    val palette = DuebookTheme.palette
    SectionCard {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(DuebookTokens.Space1)
            ) {
                Text(
                    text = subscription.name,
                    style = MaterialTheme.typography.bodyLarge,
                    color = palette.textPrimary
                )
                Text(
                    text = subscription.vendor.ifBlank {
                        state.categoryName(subscription.category_id)
                    },
                    style = MaterialTheme.typography.labelSmall,
                    color = palette.textMuted
                )
                Text(
                    text = "下次扣费 ${subscription.next_due_date ?: "—"}",
                    style = MaterialTheme.typography.labelSmall,
                    color = palette.textSecondary
                )
            }
            Column(horizontalAlignment = Alignment.End) {
                Text(
                    text = state.money(subscription.amount_minor, subscription.currency_code),
                    style = MaterialTheme.typography.titleMedium,
                    fontFamily = FontFamily.Monospace,
                    color = palette.textPrimary
                )
                Text(
                    text = state.cycleLabel(subscription),
                    style = MaterialTheme.typography.labelSmall,
                    color = palette.textMuted
                )
                Text(
                    text = statusLabel(subscription.status),
                    style = MaterialTheme.typography.labelSmall,
                    color = statusColor(subscription.status)
                )
            }
        }
    }
}

private fun statusLabel(status: String): String = when (status) {
    "active" -> "进行中"
    "trial" -> "试用中"
    "paused" -> "已暂停"
    "canceled" -> "已取消"
    "ended" -> "已结束"
    "archived" -> "已归档"
    else -> status
}

@Composable
private fun statusColor(status: String) = when (status) {
    "active" -> DuebookTheme.palette.success
    "trial" -> DuebookTheme.palette.accent
    else -> DuebookTheme.palette.textMuted
}
