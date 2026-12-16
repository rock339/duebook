package com.duebook.app.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.duebook.app.data.Account
import com.duebook.app.data.AppUiState
import com.duebook.app.data.Category
import com.duebook.app.data.Currency
import com.duebook.app.data.Ledger
import com.duebook.app.data.NewTransactionRequest
import com.duebook.app.ui.theme.DuebookTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Instrumented Compose tests. They need a device/emulator:
 * ./gradlew :app:connectedDebugAndroidTest
 */
@RunWith(AndroidJUnit4::class)
class InstrumentedScreensTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun loginScreenSubmitsCredentials() {
        var captured: Pair<String, String>? = null
        composeRule.setContent {
            DuebookTheme(darkTheme = false) {
                LoginScreen(
                    state = AppUiState(
                        signedIn = false,
                        baseUrl = "http://10.0.2.2:8080"
                    ),
                    signingIn = false,
                    onSignIn = { base, token -> captured = base to token }
                )
            }
        }

        composeRule.onNodeWithTag("login_token").performTextInput("dev-token")
        composeRule.onNodeWithTag("login_submit").performClick()

        assertNotNull(captured)
        assertEquals("dev-token", captured?.second)
    }

    @Test
    fun addTransactionDialogBuildsRequest() {
        val state = AppUiState(
            signedIn = true,
            ledger = Ledger(id = "ledger_default", name = "我的账本", base_currency = "CNY"),
            accounts = listOf(Account(id = "acc_cash", name = "现金", currency_code = "CNY")),
            categories = listOf(Category(id = "cat_food", name = "餐饮", kind = "expense")),
            currencies = listOf(Currency(code = "CNY", exponent = 2)),
            month = "2026-12"
        )
        var captured: NewTransactionRequest? = null
        composeRule.setContent {
            DuebookTheme(darkTheme = false) {
                AddTransactionForm(
                    state = state,
                    onCancel = {},
                    onSubmit = { captured = it },
                    initialDate = "2026-12-15"
                )
            }
        }

        composeRule.onNodeWithTag("tx_amount").performTextInput("12.50")
        composeRule.onNodeWithTag("tx_category_cat_food").performClick()
        composeRule.onNodeWithTag("tx_submit").performClick()

        assertNotNull(captured)
        assertEquals(1250L, captured?.amount_minor)
        assertEquals("cat_food", captured?.category_id)
        composeRule.onNodeWithText("保存").assertIsDisplayed()
    }
}
