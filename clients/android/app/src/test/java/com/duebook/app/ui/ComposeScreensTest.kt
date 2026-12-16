package com.duebook.app.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import com.duebook.app.data.Account
import com.duebook.app.data.AppUiState
import com.duebook.app.data.Category
import com.duebook.app.data.Currency
import com.duebook.app.data.Ledger
import com.duebook.app.data.NewTransactionRequest
import com.duebook.app.data.SummaryBucket
import com.duebook.app.data.Transaction
import com.duebook.app.ui.theme.DuebookTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h891dp-xhdpi")
class LoginScreenTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun typedCredentialsAreSubmitted() {
        var captured: Pair<String, String>? = null
        composeRule.setContent {
            DuebookTheme(darkTheme = false) {
                LoginScreen(
                    state = AppUiState(
                        signedIn = false,
                        baseUrl = "http://10.0.2.2:8080",
                        currencies = listOf(Currency(code = "CNY", exponent = 2))
                    ),
                    signingIn = false,
                    onSignIn = { base, token -> captured = base to token }
                )
            }
        }

        composeRule.onNodeWithTag("login_token").performTextInput("dev-token")
        composeRule.onNodeWithTag("login_submit").performClick()

        assertNotNull(captured)
        assertEquals("http://10.0.2.2:8080", captured?.first)
        assertEquals("dev-token", captured?.second)
    }

    @Test
    fun invalidTokenMessageIsVisible() {
        composeRule.setContent {
            DuebookTheme(darkTheme = false) {
                LoginScreen(
                    state = AppUiState(
                        signedIn = false,
                        baseUrl = "http://ledger.local",
                        error = "invalid or revoked token"
                    ),
                    signingIn = false,
                    onSignIn = { _, _ -> }
                )
            }
        }

        composeRule.onNodeWithText("invalid or revoked token").assertIsDisplayed()
    }
}

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h891dp-xhdpi")
class AddTransactionFormTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private val state = AppUiState(
        signedIn = true,
        ledger = Ledger(id = "ledger_default", name = "我的账本", base_currency = "CNY"),
        accounts = listOf(
            Account(id = "acc_cash", name = "现金", currency_code = "CNY"),
            Account(id = "acc_bank", name = "工资卡", currency_code = "CNY")
        ),
        categories = listOf(
            Category(id = "cat_food", name = "餐饮", kind = "expense"),
            Category(id = "cat_salary", name = "工资", kind = "income")
        ),
        currencies = listOf(Currency(code = "CNY", exponent = 2)),
        month = "2026-12"
    )

    @Test
    fun submitBuildsMinorAmountWithAccountAndCategory() {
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
        composeRule.onNodeWithTag("tx_account_acc_bank").performClick()
        composeRule.onNodeWithTag("tx_category_cat_food").performClick()
        composeRule.onNodeWithTag("tx_payee").performTextInput("楼下咖啡")
        composeRule.onNodeWithTag("tx_submit").performClick()

        val request = captured
        assertNotNull(request)
        assertEquals("expense", request?.kind)
        assertEquals("acc_bank", request?.account_id)
        assertEquals(1250L, request?.amount_minor)
        assertEquals("cat_food", request?.category_id)
        assertEquals("楼下咖啡", request?.payee)
        assertEquals("2026-12-15", request?.occurred_on)
    }

    @Test
    fun invalidAmountDisablesSubmit() {
        composeRule.setContent {
            DuebookTheme(darkTheme = false) {
                AddTransactionForm(
                    state = state,
                    onCancel = {},
                    onSubmit = { },
                    initialDate = "2026-12-15"
                )
            }
        }

        composeRule.onNodeWithTag("tx_amount").performTextReplacement("0")
        composeRule.onNodeWithText("请输入有效金额").assertIsDisplayed()
        composeRule.onNodeWithTag("tx_submit").assertIsNotEnabled()
    }
}

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h891dp-xhdpi")
class TransactionsScreenTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private val state = AppUiState(
        signedIn = true,
        ledger = Ledger(id = "ledger_default", name = "我的账本", base_currency = "CNY"),
        accounts = listOf(Account(id = "acc_cash", name = "现金", currency_code = "CNY")),
        categories = listOf(Category(id = "cat_food", name = "餐饮", kind = "expense")),
        currencies = listOf(Currency(code = "CNY", exponent = 2)),
        transactions = listOf(
            Transaction(
                id = "tx_1", kind = "expense", account_id = "acc_cash",
                amount_minor = 1250, category_id = "cat_food", payee = "楼下咖啡",
                occurred_on = "2026-12-15"
            )
        ),
        summary = listOf(
            SummaryBucket(bucket = "2026-12", income_minor = 100000, expense_minor = 1250, net_minor = 98750)
        ),
        month = "2026-12"
    )

    @Test
    fun rendersMonthSummaryAndRows() {
        composeRule.setContent {
            DuebookTheme(darkTheme = false) {
                TransactionsScreen(state = state, onRefresh = {}, onAdd = {})
            }
        }

        composeRule.onNodeWithText("本月支出").assertIsDisplayed()
        composeRule.onNodeWithText("楼下咖啡").assertIsDisplayed()
        composeRule.onNodeWithText("2026-12-15 · 餐饮").assertIsDisplayed()
    }

    @Test
    fun addButtonOpensTheDialog() {
        composeRule.setContent {
            DuebookTheme(darkTheme = false) {
                TransactionsScreen(state = state, onRefresh = {}, onAdd = {})
            }
        }

        composeRule.onNodeWithTag("add_transaction").performClick()
        composeRule.onNodeWithTag("tx_amount").assertIsDisplayed()
    }
}
