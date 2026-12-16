package com.duebook.app.ui

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardType
import com.duebook.app.data.AppUiState
import com.duebook.app.data.NewTransactionRequest
import com.duebook.app.data.Transaction
import com.duebook.app.data.parseAmountMinor
import com.duebook.app.ui.components.EmptyState
import com.duebook.app.ui.components.Metric
import com.duebook.app.ui.components.SectionCard
import com.duebook.app.ui.theme.DuebookTheme
import com.duebook.app.ui.theme.DuebookTokens
import java.time.LocalDate

@Composable
fun TransactionsScreen(
    state: AppUiState,
    onRefresh: () -> Unit,
    onAdd: (NewTransactionRequest) -> Unit
) {
    var showAddDialog by rememberSaveable { mutableStateOf(false) }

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
                        text = state.month,
                        style = MaterialTheme.typography.titleLarge,
                        color = DuebookTheme.palette.textPrimary
                    )
                    Text(
                        text = "最近 200 笔 · 作废保留审计",
                        style = MaterialTheme.typography.labelSmall,
                        color = DuebookTheme.palette.textMuted
                    )
                }
                TextButton(onClick = onRefresh, modifier = Modifier.testTag("refresh_transactions")) {
                    Text("刷新")
                }
                Button(
                    onClick = { showAddDialog = true },
                    modifier = Modifier.testTag("add_transaction")
                ) {
                    Text("记一笔")
                }
            }
        }

        item {
            val summary = state.currentSummary()
            SectionCard {
                Row(horizontalArrangement = Arrangement.spacedBy(DuebookTokens.Space6)) {
                    Column(modifier = Modifier.weight(1f)) {
                        Metric("本月支出", state.money(summary.expense_minor))
                    }
                    Column(modifier = Modifier.weight(1f)) {
                        Metric("本月收入", state.money(summary.income_minor))
                    }
                    Column(modifier = Modifier.weight(1f)) {
                        Metric("本月结余", state.money(summary.net_minor))
                    }
                }
            }
        }

        if (showAddDialog) {
            item {
                AddTransactionForm(
                    state = state,
                    onCancel = { showAddDialog = false },
                    onSubmit = { request ->
                        showAddDialog = false
                        onAdd(request)
                    }
                )
            }
        }

        if (state.transactions.isEmpty()) {
            item { EmptyState("本月还没有流水") }
        } else {
            items(state.transactions, key = { it.id }) { transaction ->
                TransactionRow(state, transaction)
            }
        }
    }
}

@Composable
private fun TransactionRow(state: AppUiState, transaction: Transaction) {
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
                    text = transaction.payee.ifBlank { transaction.note.ifBlank { "—" } },
                    style = MaterialTheme.typography.bodyLarge,
                    color = palette.textPrimary
                )
                Text(
                    text = "${transaction.occurred_on} · ${state.categoryName(transaction.category_id)}",
                    style = MaterialTheme.typography.labelSmall,
                    color = palette.textMuted
                )
                Text(
                    text = "${state.accountName(transaction.account_id)} · ${transaction.currency_code}",
                    style = MaterialTheme.typography.labelSmall,
                    color = palette.textSecondary
                )
            }
            Column(horizontalAlignment = Alignment.End) {
                val sign = when {
                    transaction.kind == "income" -> "+"
                    transaction.kind == "expense" -> "-"
                    transaction.transfer_direction == "in" -> "+"
                    else -> "-"
                }
                Text(
                    text = sign + state.money(transaction.amount_minor, transaction.currency_code),
                    style = MaterialTheme.typography.titleMedium,
                    fontFamily = FontFamily.Monospace,
                    color = if (transaction.kind == "income") palette.success else palette.textPrimary
                )
                if (transaction.fx_pending) {
                    Text(
                        text = "待补汇率",
                        style = MaterialTheme.typography.labelSmall,
                        color = palette.warning
                    )
                } else if (transaction.status != "posted") {
                    Text(
                        text = if (transaction.status == "void") "已作废" else transaction.status,
                        style = MaterialTheme.typography.labelSmall,
                        color = palette.textMuted
                    )
                }
            }
        }
    }
}

@Composable
fun AddTransactionForm(
    state: AppUiState,
    onCancel: () -> Unit,
    onSubmit: (NewTransactionRequest) -> Unit,
    initialDate: String = LocalDate.now().toString()
) {
    var kind by rememberSaveable { mutableStateOf("expense") }
    var amount by rememberSaveable { mutableStateOf("") }
    var accountId by rememberSaveable {
        mutableStateOf(state.accounts.firstOrNull()?.id.orEmpty())
    }
    var categoryId by rememberSaveable { mutableStateOf<String?>(null) }
    var occurredOn by rememberSaveable { mutableStateOf(initialDate) }
    var payee by rememberSaveable { mutableStateOf("") }

    val account = state.accounts.firstOrNull { it.id == accountId }
    val exponent = state.exponentFor(account?.currency_code ?: state.baseCurrency)
    val amountMinor = parseAmountMinor(amount, exponent)
    val categories = state.categories.filter { it.kind == kind }

    SectionCard {
        Text(
            text = "记一笔",
            style = MaterialTheme.typography.titleMedium,
            color = DuebookTheme.palette.textPrimary
        )

        Row(horizontalArrangement = Arrangement.spacedBy(DuebookTokens.Space2)) {
            FilterChip(
                selected = kind == "expense",
                onClick = {
                    kind = "expense"
                    categoryId = null
                },
                label = { Text("支出") },
                modifier = Modifier.testTag("tx_kind_expense")
            )
            FilterChip(
                selected = kind == "income",
                onClick = {
                    kind = "income"
                    categoryId = null
                },
                label = { Text("收入") },
                modifier = Modifier.testTag("tx_kind_income")
            )
        }

        OutlinedTextField(
            value = amount,
            onValueChange = { amount = it },
            modifier = Modifier
                .fillMaxWidth()
                .testTag("tx_amount"),
            label = {
                Text("金额（${account?.currency_code ?: state.baseCurrency}）")
            },
            singleLine = true,
            isError = amount.isNotBlank() && amountMinor == null,
            supportingText = {
                if (amount.isNotBlank() && amountMinor == null) {
                    Text("请输入有效金额")
                }
            },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal)
        )

        Text("账户", style = MaterialTheme.typography.labelSmall)
        Row(
            modifier = Modifier.horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(DuebookTokens.Space2)
        ) {
            state.accounts.forEach { candidate ->
                FilterChip(
                    selected = candidate.id == accountId,
                    onClick = { accountId = candidate.id },
                    label = { Text(candidate.name) },
                    modifier = Modifier.testTag("tx_account_${candidate.id}")
                )
            }
        }

        Text("分类", style = MaterialTheme.typography.labelSmall)
        Row(
            modifier = Modifier.horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(DuebookTokens.Space2)
        ) {
            FilterChip(
                selected = categoryId == null,
                onClick = { categoryId = null },
                label = { Text("未分类") },
                modifier = Modifier.testTag("tx_category_none")
            )
            categories.forEach { candidate ->
                FilterChip(
                    selected = categoryId == candidate.id,
                    onClick = { categoryId = candidate.id },
                    label = { Text(candidate.name) },
                    modifier = Modifier.testTag("tx_category_${candidate.id}")
                )
            }
        }

        OutlinedTextField(
            value = occurredOn,
            onValueChange = { occurredOn = it },
            modifier = Modifier
                .fillMaxWidth()
                .testTag("tx_date"),
            label = { Text("日期") },
            singleLine = true
        )

        OutlinedTextField(
            value = payee,
            onValueChange = { payee = it },
            modifier = Modifier
                .fillMaxWidth()
                .testTag("tx_payee"),
            label = { Text("商家 / 备注") },
            singleLine = true
        )

        Row(horizontalArrangement = Arrangement.spacedBy(DuebookTokens.Space2)) {
            Button(
                onClick = {
                    val minor = amountMinor ?: return@Button
                    onSubmit(
                        NewTransactionRequest(
                            kind = kind,
                            account_id = accountId,
                            amount_minor = minor,
                            category_id = categoryId,
                            payee = payee,
                            occurred_on = occurredOn
                        )
                    )
                },
                enabled = amountMinor != null && accountId.isNotBlank() && occurredOn.isNotBlank(),
                modifier = Modifier.testTag("tx_submit")
            ) {
                Text("保存")
            }
            TextButton(onClick = onCancel) {
                Text("取消")
            }
        }
    }
}
