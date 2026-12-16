package com.duebook.app.ui

import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.viewModelScope
import com.duebook.app.data.AppUiState
import com.duebook.app.data.LedgerRepository
import com.duebook.app.data.NewTransactionRequest
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

class AppViewModel(private val repository: LedgerRepository) : ViewModel() {

    val state: StateFlow<AppUiState> = repository.state
    private val _signingIn = MutableStateFlow(false)
    val signingIn: StateFlow<Boolean> = _signingIn.asStateFlow()

    init {
        viewModelScope.launch { repository.restoreSession() }
    }

    fun signIn(baseUrl: String, token: String) {
        viewModelScope.launch {
            _signingIn.value = true
            repository.signIn(baseUrl, token)
            _signingIn.value = false
        }
    }

    fun signOut() {
        repository.signOut()
    }

    fun refresh() {
        viewModelScope.launch { repository.sync() }
    }

    fun addTransaction(request: NewTransactionRequest) {
        viewModelScope.launch { repository.addTransaction(request) }
    }

    companion object {
        fun factory(repository: LedgerRepository): ViewModelProvider.Factory =
            object : ViewModelProvider.Factory {
                @Suppress("UNCHECKED_CAST")
                override fun <T : ViewModel> create(modelClass: Class<T>): T =
                    AppViewModel(repository) as T
            }
    }
}
