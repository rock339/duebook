package com.duebook.app

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.viewModels
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import com.duebook.app.data.EncryptedTokenStore
import com.duebook.app.data.LedgerRepository
import com.duebook.app.ui.AppViewModel
import com.duebook.app.ui.DuebookRoot
import com.duebook.app.ui.theme.DuebookTheme

class MainActivity : ComponentActivity() {

    private val repository by lazy {
        LedgerRepository(EncryptedTokenStore(applicationContext))
    }

    private val viewModel: AppViewModel by viewModels {
        AppViewModel.factory(repository)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            DuebookTheme {
                DuebookApp(viewModel)
            }
        }
    }
}

@Composable
private fun DuebookApp(viewModel: AppViewModel) {
    val state by viewModel.state.collectAsState()
    val signingIn by viewModel.signingIn.collectAsState()
    DuebookRoot(
        state = state,
        signingIn = signingIn,
        onSignIn = viewModel::signIn,
        onSignOut = viewModel::signOut,
        onRefresh = viewModel::refresh,
        onAddTransaction = viewModel::addTransaction
    )
}
