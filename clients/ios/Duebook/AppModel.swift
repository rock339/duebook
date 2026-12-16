import Combine
import Foundation

struct AppState {
    var signedIn = false
    var baseURLText = "http://localhost:8080"
    var loading = false
    var error = ""
    var notice = ""
    var ledger: Ledger?
    var user: User?
    var sessions: [LoginSession] = []
    var accounts: [Account] = []
    var categories: [Category] = []
    var currencies: [Currency] = []
    var transactions: [Transaction] = []
    var subscriptions: [Subscription] = []
    var summary: [SummaryBucket] = []
    var categoryReport: [CategorySlice] = []
    var forecast = Forecast(
        currency: "CNY",
        monthlyEquivalentMinor: 0,
        months: [],
        totalCommittedMinor: 0,
        assumption: ""
    )
    var month = AppState.currentMonth()

    static func currentMonth() -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyy-MM"
        return formatter.string(from: Date())
    }

    var baseCurrency: String { ledger?.baseCurrency ?? "CNY" }

    func exponent(for code: String? = nil) -> Int {
        let target = code ?? baseCurrency
        return currencies.first(where: { $0.code == target })?.exponent ?? 2
    }

    func money(_ minor: Int64, currency: String? = nil) -> String {
        formatMinor(minor, exponent: exponent(for: currency))
    }

    func accountName(_ id: String) -> String {
        accounts.first(where: { $0.id == id })?.name ?? "—"
    }

    func categoryName(_ id: String?) -> String {
        guard let id else { return "未分类" }
        return categories.first(where: { $0.id == id })?.name ?? "未分类"
    }

    func currentSummary() -> SummaryBucket {
        summary.first(where: { $0.bucket == month })
            ?? SummaryBucket(bucket: month, incomeMinor: 0, expenseMinor: 0, netMinor: 0)
    }

    func cycleLabel(_ subscription: Subscription) -> String {
        let unit: String
        switch subscription.cycleUnit {
        case "day": unit = "天"
        case "week": unit = "周"
        case "month": unit = "个月"
        case "year": unit = "年"
        default: unit = subscription.cycleUnit
        }
        return subscription.cycleInterval <= 1 ? "每\(unit)" : "每 \(subscription.cycleInterval) \(unit)"
    }
}

@MainActor
final class AppModel: ObservableObject {
    @Published private(set) var state = AppState()
    @Published private(set) var signingIn = false

    private let store: any TokenStore
    private let apiFactory: (URL, String) -> any LedgerAPI
    private var api: (any LedgerAPI)?

    init(
        store: any TokenStore = KeychainTokenStore(),
        apiFactory: @escaping (URL, String) -> any LedgerAPI = { base, token in
            APIClient(baseURL: base, token: token)
        }
    ) {
        self.store = store
        self.apiFactory = apiFactory
        if let session = store.load() {
            api = apiFactory(session.baseURL, session.token)
            state.signedIn = true
            state.baseURLText = session.baseURL.absoluteString
        }
    }

    func signIn(baseURLText: String, email: String, password: String) async {
        let normalizedEmail = email.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let base = APIClient.normalizeBaseURL(baseURLText),
              !normalizedEmail.isEmpty,
              !password.isEmpty else {
            state.error = "请输入服务地址、邮箱与密码"
            return
        }
        signingIn = true
        state.error = ""
        let candidate = apiFactory(base, "")
        do {
            let result = try await candidate.login(email: normalizedEmail, password: password)
            try store.save(Session(
                baseURL: base,
                token: result.token,
                email: normalizedEmail
            ))
            api = apiFactory(base, result.token)
            state.signedIn = true
            state.baseURLText = base.absoluteString
            state.user = result.user
            try await loadAll()
        } catch {
            state.signedIn = false
            state.error = error.localizedDescription
        }
        signingIn = false
    }

    func signOut() async {
        if let api {
            try? await api.logout()
        }
        signOutLocally(notice: "已退出登录")
    }

    func refresh() async {
        guard api != nil else { return }
        state.loading = true
        state.error = ""
        do {
            try await loadAll()
        } catch {
            handleAuthError(error)
        }
        state.loading = false
    }

    func addTransaction(_ request: NewTransactionRequest) async {
        guard let api else { return }
        state.loading = true
        state.error = ""
        state.notice = ""
        do {
            _ = try await api.createTransaction(request)
            try await loadAll()
            state.notice = "已记入一笔"
        } catch {
            handleAuthError(error)
        }
        state.loading = false
    }

    func changePassword(currentPassword: String, newPassword: String) async {
        guard let api else { return }
        do {
            try await api.changePassword(
                currentPassword: currentPassword,
                newPassword: newPassword
            )
            signOutLocally(notice: "密码已修改，所有会话失效，请重新登录")
        } catch {
            handleAuthError(error)
        }
    }

    func loadSessions() async {
        guard let api else { return }
        do {
            state.sessions = try await api.sessions()
        } catch {
            handleAuthError(error)
        }
    }

    func revokeSession(_ session: LoginSession) async {
        guard let api else { return }
        do {
            try await api.revokeSession(id: session.id)
            if session.current {
                signOutLocally(notice: "当前会话已吊销，请重新登录")
                return
            }
            state.notice = "会话已吊销"
            await loadSessions()
        } catch {
            handleAuthError(error)
        }
    }

    func changeMonth(_ month: String) {
        state.month = month
        Task { await refresh() }
    }

    private func signOutLocally(notice: String) {
        store.clear()
        api = nil
        let baseURL = state.baseURLText
        state = AppState(baseURLText: baseURL)
        state.notice = notice
    }

    private func handleAuthError(_ error: Error) {
        if let apiError = error as? APIError,
           case let .problem(status, _, _) = apiError,
           status == 401 {
            signOutLocally(notice: "会话已过期，请重新登录")
            return
        }
        state.error = error.localizedDescription
    }

    private func loadAll() async throws {
        guard let api else { return }
        let bounds = APIClient.monthBounds(state.month)
            ?? (start: "\(state.month)-01", end: "\(state.month)-31")

        let profile = try await api.currentUser()
        let ledger = try await api.ledger()
        let accounts = try await api.accounts()
        let categories = try await api.categories()
        let currencies = try await api.currencies()
        let transactions = try await api.transactions(month: state.month)
        let subscriptions = try await api.subscriptions()
        let summary = try await api.summary(from: bounds.start, to: bounds.end)
        let categoryReport = try await api.categoryReport(from: bounds.start, to: bounds.end)
        let forecast = try await api.forecast()

        state.user = profile.user
        state.ledger = ledger
        state.accounts = accounts
        state.categories = categories
        state.currencies = currencies
        state.transactions = transactions
        state.subscriptions = subscriptions
        state.summary = summary
        state.categoryReport = categoryReport
        state.forecast = forecast
        state.error = ""
    }
}
