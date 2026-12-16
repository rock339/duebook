import XCTest
@testable import Duebook

private final class FakeTokenStore: TokenStore {
    var session: Session?

    func load() -> Session? { session }
    func save(_ session: Session) throws { self.session = session }
    func clear() { session = nil }
}

private final class FakeAPI: LedgerAPI {
    var ledgerFailure: Error?
    var loginFailure: Error?
    var unauthorizedNext = false
    var createdRequests: [NewTransactionRequest] = []
    var summaryRange: (String, String)?
    var logoutCalled = false
    var changedPasswords: [(String, String)] = []
    var revokedSessions: [String] = []
    var sessionsValue: [LoginSession] = [
        LoginSession(
            id: "sess_current", userID: "usr_admin", userAgent: "iPhone",
            ip: "127.0.0.1", createdAt: "2026-12-15T00:00:00Z",
            lastSeenAt: "2026-12-15T01:00:00Z", expiresAt: "2027-01-14T00:00:00Z",
            current: true
        )
    ]

    private var user: User {
        User(
            id: "usr_admin", email: "admin@example.com", displayName: "管理员",
            role: "admin", status: "active", ledgerID: "ledger_default", version: 1
        )
    }

    func login(email: String, password: String) async throws -> AuthResponse {
        if let loginFailure { throw loginFailure }
        return AuthResponse(
            token: "session-token",
            expiresAt: "2027-01-14T00:00:00Z",
            sessionID: "sess_current",
            user: user
        )
    }

    func currentUser() async throws -> CurrentUserResponse {
        if unauthorizedNext {
            throw APIError.problem(status: 401, code: "unauthorized", detail: "expired")
        }
        return CurrentUserResponse(user: user, sessionID: "sess_current", bootstrap: false)
    }

    func logout() async throws {
        logoutCalled = true
    }

    func changePassword(currentPassword: String, newPassword: String) async throws {
        changedPasswords.append((currentPassword, newPassword))
    }

    func sessions() async throws -> [LoginSession] {
        sessionsValue
    }

    func revokeSession(id: String) async throws {
        revokedSessions.append(id)
    }

    func ledger() async throws -> Ledger {
        if let ledgerFailure { throw ledgerFailure }
        return Ledger(
            id: "ledger_default",
            name: "我的账本",
            baseCurrency: "CNY",
            timezone: "Asia/Shanghai",
            version: 1
        )
    }

    func accounts() async throws -> [Account] {
        [Account(
            id: "acc_cash",
            name: "现金",
            type: "cash",
            currencyCode: "CNY",
            openingBalanceMinor: 0,
            balanceMinor: 100000,
            version: 1
        )]
    }

    func categories() async throws -> [Category] {
        [
            Category(id: "cat_food", name: "餐饮", kind: "expense", parentID: nil, icon: "", version: 1),
            Category(id: "cat_salary", name: "工资", kind: "income", parentID: nil, icon: "", version: 1)
        ]
    }

    func currencies() async throws -> [Currency] {
        [Currency(code: "CNY", name: "人民币", symbol: "¥", exponent: 2)]
    }

    func transactions(month: String) async throws -> [Transaction] {
        [Transaction(
            id: "tx_1",
            kind: "expense",
            accountID: "acc_cash",
            amountMinor: 1250,
            currencyCode: "CNY",
            categoryID: "cat_food",
            payee: "咖啡",
            note: "",
            occurredOn: "2026-12-15",
            status: "posted",
            fxPending: false,
            baseAmountMinor: 1250,
            version: 1
        )]
    }

    func subscriptions() async throws -> [Subscription] {
        [Subscription(
            id: "sub_icloud",
            name: "iCloud+ 200GB",
            vendor: "Apple",
            categoryID: "cat_food",
            accountID: "acc_cash",
            currencyCode: "CNY",
            amountMinor: 2100,
            cycleUnit: "month",
            cycleInterval: 1,
            nextDueDate: "2026-12-31",
            status: "active",
            autoRenew: true,
            version: 1
        )]
    }

    func summary(from: String, to: String) async throws -> [SummaryBucket] {
        summaryRange = (from, to)
        return [SummaryBucket(bucket: "2026-12", incomeMinor: 10000, expenseMinor: 1250, netMinor: 8750)]
    }

    func categoryReport(from: String, to: String) async throws -> [CategorySlice] {
        [CategorySlice(categoryID: "cat_food", name: "餐饮", amountMinor: 1250, ratio: "1.0000")]
    }

    func forecast() async throws -> Forecast {
        Forecast(
            currency: "CNY",
            monthlyEquivalentMinor: 2100,
            months: [ForecastMonth(month: "2026-12", committedMinor: 2100, trialConversionMinor: 0)],
            totalCommittedMinor: 25200,
            assumption: "按当前价估算"
        )
    }

    func createTransaction(_ request: NewTransactionRequest) async throws -> Transaction {
        createdRequests.append(request)
        return Transaction(
            id: "tx_new",
            kind: request.kind,
            accountID: request.accountID,
            amountMinor: request.amountMinor,
            currencyCode: "CNY",
            categoryID: request.categoryID,
            payee: request.payee,
            note: request.note,
            occurredOn: request.occurredOn,
            status: "posted",
            fxPending: false,
            baseAmountMinor: request.amountMinor,
            version: 1
        )
    }
}

@MainActor
final class AppModelTests: XCTestCase {

    func testSignInStoresSessionAndHydratesState() async {
        let store = FakeTokenStore()
        let api = FakeAPI()
        let model = AppModel(store: store, apiFactory: { _, _ in api })

        await model.signIn(
            baseURLText: "ledger.local:8080",
            email: "admin@example.com",
            password: "password123"
        )

        XCTAssertTrue(model.state.signedIn)
        XCTAssertEqual(store.session?.token, "session-token")
        XCTAssertEqual(store.session?.email, "admin@example.com")
        XCTAssertEqual(store.session?.baseURL.absoluteString, "http://ledger.local:8080/api/v1")
        XCTAssertEqual(model.state.user?.role, "admin")
        XCTAssertEqual(model.state.accounts.count, 1)
        XCTAssertEqual(model.state.transactions.count, 1)
        XCTAssertEqual(model.state.subscriptions.count, 1)
        XCTAssertEqual(model.state.money(1250), "12.50")
        XCTAssertEqual(model.state.currentSummary().expenseMinor, 1250)
        XCTAssertEqual(api.summaryRange?.0, "2026-12-01")
    }

    func testSignInFailureKeepsUserSignedOut() async {
        let store = FakeTokenStore()
        let api = FakeAPI()
        api.loginFailure = APIError.problem(
            status: 401,
            code: "invalid_credentials",
            detail: "email or password is incorrect"
        )
        let model = AppModel(store: store, apiFactory: { _, _ in api })

        await model.signIn(
            baseURLText: "http://ledger.local",
            email: "admin@example.com",
            password: "wrong"
        )

        XCTAssertFalse(model.state.signedIn)
        XCTAssertEqual(model.state.error, "email or password is incorrect")
        XCTAssertNil(store.session)
    }

    func testAddTransactionPostsThenRefreshes() async {
        let store = FakeTokenStore()
        let api = FakeAPI()
        let model = AppModel(store: store, apiFactory: { _, _ in api })
        await model.signIn(
            baseURLText: "http://ledger.local",
            email: "admin@example.com",
            password: "password123"
        )

        let request = NewTransactionRequest(
            kind: "expense",
            accountID: "acc_cash",
            amountMinor: 1250,
            categoryID: "cat_food",
            payee: "咖啡",
            note: "",
            occurredOn: "2026-12-15"
        )
        await model.addTransaction(request)

        XCTAssertEqual(api.createdRequests.count, 1)
        XCTAssertEqual(api.createdRequests.first?.amountMinor, 1250)
        XCTAssertEqual(model.state.notice, "已记入一笔")
        XCTAssertFalse(model.state.loading)
    }

    func testSignOutClearsKeychainSession() async {
        let store = FakeTokenStore()
        let api = FakeAPI()
        let model = AppModel(store: store, apiFactory: { _, _ in api })
        await model.signIn(
            baseURLText: "http://ledger.local",
            email: "admin@example.com",
            password: "password123"
        )
        XCTAssertTrue(model.state.signedIn)

        await model.signOut()

        XCTAssertFalse(model.state.signedIn)
        XCTAssertNil(store.session)
        XCTAssertTrue(api.logoutCalled)
    }

    func testUnauthorizedResponseReturnsToLogin() async {
        let store = FakeTokenStore()
        let api = FakeAPI()
        let model = AppModel(store: store, apiFactory: { _, _ in api })
        await model.signIn(
            baseURLText: "http://ledger.local",
            email: "admin@example.com",
            password: "password123"
        )
        api.unauthorizedNext = true

        await model.refresh()

        XCTAssertFalse(model.state.signedIn)
        XCTAssertNil(store.session)
        XCTAssertEqual(model.state.notice, "会话已过期，请重新登录")
    }

    func testSessionsAndPasswordChange() async {
        let store = FakeTokenStore()
        let api = FakeAPI()
        let model = AppModel(store: store, apiFactory: { _, _ in api })
        await model.signIn(
            baseURLText: "http://ledger.local",
            email: "admin@example.com",
            password: "password123"
        )

        await model.loadSessions()
        XCTAssertEqual(model.state.sessions.count, 1)
        await model.revokeSession(model.state.sessions[0])
        XCTAssertFalse(model.state.signedIn)
        XCTAssertNil(store.session)

        await model.signIn(
            baseURLText: "http://ledger.local",
            email: "admin@example.com",
            password: "password123"
        )
        await model.changePassword(currentPassword: "password123", newPassword: "newpassword123")
        XCTAssertEqual(api.changedPasswords.count, 1)
        XCTAssertEqual(api.changedPasswords.first?.1, "newpassword123")
        XCTAssertFalse(model.state.signedIn)
        XCTAssertNil(store.session)
    }

    func testRestoresSavedSessionOnLaunch() {
        let store = FakeTokenStore()
        store.session = Session(
            baseURL: URL(string: "http://ledger.local/api/v1")!,
            token: "saved",
            email: "admin@example.com"
        )
        let api = FakeAPI()

        let model = AppModel(store: store, apiFactory: { _, _ in api })

        XCTAssertTrue(model.state.signedIn)
        XCTAssertEqual(model.state.baseURLText, "http://ledger.local/api/v1")
    }
}

final class MoneyTests: XCTestCase {
    func testParseAmountMinor() {
        XCTAssertEqual(parseAmountMinor("12.50", exponent: 2), 1250)
        XCTAssertEqual(parseAmountMinor("1000", exponent: 0), 1000)
        XCTAssertEqual(parseAmountMinor("1.2345", exponent: 3), 1235)
        XCTAssertEqual(parseAmountMinor("1.005", exponent: 2), 101)
        XCTAssertNil(parseAmountMinor("", exponent: 2))
        XCTAssertNil(parseAmountMinor("0", exponent: 2))
        XCTAssertNil(parseAmountMinor("-3", exponent: 2))
        XCTAssertNil(parseAmountMinor("abc", exponent: 2))
    }

    func testFormatMinor() {
        XCTAssertEqual(formatMinor(1250, exponent: 2), "12.50")
        XCTAssertEqual(formatMinor(1000, exponent: 0), "1,000")
        XCTAssertEqual(formatMinor(1235, exponent: 3), "1.235")
    }
}
