package com.duebook.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import com.duebook.app.data.AppUiState
import com.duebook.app.data.NewTransactionRequest
import com.duebook.app.ui.components.Banner
import com.duebook.app.ui.components.BannerTone
import com.duebook.app.ui.theme.DuebookTheme
import com.duebook.app.ui.theme.DuebookTokens

private data class Tab(val label: String, val glyph: String)

private val tabs = listOf(
    Tab("流水", "账"),
    Tab("订阅", "订"),
    Tab("报表", "报")
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DuebookRoot(
    state: AppUiState,
    signingIn: Boolean,
    onSignIn: (String, String) -> Unit,
    onSignOut: () -> Unit,
    onRefresh: () -> Unit,
    onAddTransaction: (NewTransactionRequest) -> Unit
) {
    if (!state.signedIn) {
        LoginScreen(state = state, signingIn = signingIn, onSignIn = onSignIn)
        return
    }

    val palette = DuebookTheme.palette
    var tab by rememberSaveable { mutableIntStateOf(0) }

    Scaffold(
        containerColor = palette.bgBase,
        topBar = {
            TopAppBar(
                title = {
                    Column {
                        Text(
                            text = "记账与订阅",
                            style = MaterialTheme.typography.titleMedium,
                            color = palette.textPrimary
                        )
                        Text(
                            text = state.ledger?.name ?: "未连接",
                            style = MaterialTheme.typography.labelSmall,
                            color = palette.textMuted
                        )
                    }
                },
                actions = {
                    if (state.loading) {
                        CircularProgressIndicator(
                            modifier = Modifier
                                .size(DuebookTokens.Space4)
                                .padding(end = DuebookTokens.Space2),
                            strokeWidth = DuebookTokens.BorderWidth * 2,
                            color = palette.accent
                        )
                    }
                    TextButton(onClick = onSignOut, modifier = Modifier.testTag("sign_out")) {
                        Text("退出")
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = palette.bgBase)
            )
        },
        bottomBar = {
            NavigationBar(containerColor = palette.surface) {
                tabs.forEachIndexed { index, item ->
                    NavigationBarItem(
                        selected = tab == index,
                        onClick = { tab = index },
                        icon = {
                            Text(
                                text = item.glyph,
                                style = MaterialTheme.typography.labelSmall
                            )
                        },
                        label = { Text(item.label) },
                        modifier = Modifier.testTag("tab_${item.label}")
                    )
                }
            }
        }
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
        ) {
            if (state.notice.isNotBlank()) {
                Banner(state.notice, BannerTone.Success, Modifier.testTag("notice"))
            }
            if (state.error.isNotBlank()) {
                Banner(state.error, BannerTone.Error, Modifier.testTag("error"))
            }
            when (tab) {
                0 -> TransactionsScreen(
                    state = state,
                    onRefresh = onRefresh,
                    onAdd = onAddTransaction
                )
                1 -> SubscriptionsScreen(state = state, onRefresh = onRefresh)
                else -> ReportsScreen(state = state, onRefresh = onRefresh)
            }
        }
    }
}
