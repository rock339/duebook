package com.duebook.app.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import com.duebook.app.data.AppUiState
import com.duebook.app.ui.components.Banner
import com.duebook.app.ui.components.BannerTone
import com.duebook.app.ui.theme.DuebookTheme
import com.duebook.app.ui.theme.DuebookTokens

@Composable
fun LoginScreen(
    state: AppUiState,
    signingIn: Boolean,
    onSignIn: (String, String) -> Unit
) {
    val palette = DuebookTheme.palette
    var baseUrl by rememberSaveable { mutableStateOf(state.baseUrl) }
    var token by rememberSaveable { mutableStateOf("") }

    Surface(modifier = Modifier.fillMaxSize(), color = palette.bgBase) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(DuebookTokens.Space6),
            verticalArrangement = Arrangement.spacedBy(DuebookTokens.Space4)
        ) {
            Text(
                text = "Duebook",
                style = MaterialTheme.typography.displaySmall,
                color = palette.textPrimary
            )
            Text(
                text = "记账与订阅 · 自托管",
                style = MaterialTheme.typography.bodyLarge,
                color = palette.textSecondary
            )

            if (state.error.isNotBlank()) {
                Banner(
                    text = state.error,
                    tone = BannerTone.Error,
                    modifier = Modifier.testTag("login_error")
                )
            }

            OutlinedTextField(
                value = baseUrl,
                onValueChange = { baseUrl = it },
                modifier = Modifier
                    .fillMaxWidth()
                    .testTag("login_base_url"),
                label = { Text("服务地址") },
                placeholder = { Text("http://10.0.2.2:8080") },
                singleLine = true,
                supportingText = { Text("可省略 /api/v1，客户端会自动补全") },
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Uri,
                    imeAction = ImeAction.Next
                )
            )

            OutlinedTextField(
                value = token,
                onValueChange = { token = it },
                modifier = Modifier
                    .fillMaxWidth()
                    .testTag("login_token"),
                label = { Text("API 令牌") },
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                supportingText = { Text("对应服务端 API_TOKEN 或创建的长期令牌") },
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Password,
                    imeAction = ImeAction.Done
                )
            )

            Button(
                onClick = { onSignIn(baseUrl, token) },
                enabled = !signingIn && baseUrl.isNotBlank() && token.isNotBlank(),
                modifier = Modifier
                    .fillMaxWidth()
                    .testTag("login_submit")
            ) {
                Text(if (signingIn) "登录中…" else "登录")
            }

            Text(
                text = "令牌只保存在本机 Keystore 加密存储；账本数据由你的服务器持有。",
                style = MaterialTheme.typography.labelSmall,
                color = palette.textMuted
            )
        }
    }
}
