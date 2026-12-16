import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

enum APIError: LocalizedError, Equatable {
    case invalidBaseURL
    case problem(status: Int, code: String, detail: String)
    case decoding(String)
    case transport(String)

    var errorDescription: String? {
        switch self {
        case .invalidBaseURL:
            return "服务地址无效"
        case let .problem(_, _, detail):
            return detail
        case let .decoding(message):
            return "响应解析失败：\(message)"
        case let .transport(message):
            return "网络请求失败：\(message)"
        }
    }
}

protocol LedgerAPI {
    func login(email: String, password: String) async throws -> AuthResponse
    func currentUser() async throws -> CurrentUserResponse
    func logout() async throws
    func changePassword(currentPassword: String, newPassword: String) async throws
    func sessions() async throws -> [LoginSession]
    func revokeSession(id: String) async throws
    func ledger() async throws -> Ledger
    func accounts() async throws -> [Account]
    func categories() async throws -> [Category]
    func currencies() async throws -> [Currency]
    func transactions(month: String) async throws -> [Transaction]
    func subscriptions() async throws -> [Subscription]
    func summary(from: String, to: String) async throws -> [SummaryBucket]
    func categoryReport(from: String, to: String) async throws -> [CategorySlice]
    func forecast() async throws -> Forecast
    func createTransaction(_ request: NewTransactionRequest) async throws -> Transaction
}

/// URLSession client for the single documented /api/v1 surface.
struct APIClient: LedgerAPI {
    let baseURL: URL
    let token: String
    let session: URLSession

    private let decoder = JSONDecoder()

    init(baseURL: URL, token: String, session: URLSession = .shared) {
        self.baseURL = baseURL
        self.token = token
        self.session = session
    }

    /// Accepts `host:port`, `http://host:port` or a full `/api/v1` base.
    static func normalizeBaseURL(_ raw: String) -> URL? {
        var text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return nil }
        if !text.lowercased().hasPrefix("http://"), !text.lowercased().hasPrefix("https://") {
            text = "http://" + text
        }
        while text.hasSuffix("/") {
            text.removeLast()
        }
        if !text.hasSuffix("/api/v1") {
            text += "/api/v1"
        }
        return URL(string: text)
    }

    static func monthBounds(_ month: String) -> (start: String, end: String)? {
        let parts = month.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 2 else { return nil }
        var components = DateComponents()
        components.year = parts[0]
        components.month = parts[1]
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(secondsFromGMT: 0) ?? .current
        guard let date = calendar.date(from: components),
              let range = calendar.range(of: .day, in: .month, for: date) else {
            return nil
        }
        return ("\(month)-01", String(format: "%@-%02d", month, range.count))
    }

    func ledger() async throws -> Ledger {
        try await send("GET", path: "ledger", as: Ledger.self)
    }

    func login(email: String, password: String) async throws -> AuthResponse {
        let body = try JSONEncoder().encode(LoginRequest(email: email, password: password))
        return try await send("POST", path: "auth/login", body: body, as: AuthResponse.self)
    }

    func currentUser() async throws -> CurrentUserResponse {
        try await send("GET", path: "auth/me", as: CurrentUserResponse.self)
    }

    func logout() async throws {
        try await sendVoid("POST", path: "auth/logout", body: Data("{}".utf8))
    }

    func changePassword(currentPassword: String, newPassword: String) async throws {
        let body = try JSONEncoder().encode(ChangePasswordRequest(
            currentPassword: currentPassword,
            newPassword: newPassword
        ))
        try await sendVoid("POST", path: "auth/password", body: body)
    }

    func sessions() async throws -> [LoginSession] {
        let envelope: ListEnvelope<LoginSession> = try await send(
            "GET", path: "auth/sessions", as: ListEnvelope<LoginSession>.self
        )
        return envelope.data
    }

    func revokeSession(id: String) async throws {
        try await sendVoid("DELETE", path: "auth/sessions/\(id)", body: nil)
    }

    func accounts() async throws -> [Account] {
        let envelope: ListEnvelope<Account> = try await send("GET", path: "accounts", as: ListEnvelope<Account>.self)
        return envelope.data
    }

    func categories() async throws -> [Category] {
        let envelope: ListEnvelope<Category> = try await send("GET", path: "categories", as: ListEnvelope<Category>.self)
        return envelope.data
    }

    func currencies() async throws -> [Currency] {
        let envelope: ListEnvelope<Currency> = try await send("GET", path: "currencies", as: ListEnvelope<Currency>.self)
        return envelope.data
    }

    func transactions(month: String) async throws -> [Transaction] {
        guard let bounds = Self.monthBounds(month) else {
            throw APIError.invalidBaseURL
        }
        let envelope: ListEnvelope<Transaction> = try await send(
            "GET",
            path: "transactions",
            query: [
                URLQueryItem(name: "from", value: bounds.start),
                URLQueryItem(name: "to", value: bounds.end),
                URLQueryItem(name: "limit", value: "200")
            ],
            as: ListEnvelope<Transaction>.self
        )
        return envelope.data
    }

    func subscriptions() async throws -> [Subscription] {
        let envelope: ListEnvelope<Subscription> = try await send(
            "GET", path: "subscriptions", as: ListEnvelope<Subscription>.self
        )
        return envelope.data
    }

    func summary(from: String, to: String) async throws -> [SummaryBucket] {
        let envelope: ListEnvelope<SummaryBucket> = try await send(
            "GET",
            path: "reports/summary",
            query: [
                URLQueryItem(name: "from", value: from),
                URLQueryItem(name: "to", value: to),
                URLQueryItem(name: "granularity", value: "month")
            ],
            as: ListEnvelope<SummaryBucket>.self
        )
        return envelope.data
    }

    func categoryReport(from: String, to: String) async throws -> [CategorySlice] {
        let envelope: ListEnvelope<CategorySlice> = try await send(
            "GET",
            path: "reports/categories",
            query: [
                URLQueryItem(name: "from", value: from),
                URLQueryItem(name: "to", value: to)
            ],
            as: ListEnvelope<CategorySlice>.self
        )
        return envelope.data
    }

    func forecast() async throws -> Forecast {
        try await send(
            "GET",
            path: "reports/subscriptions/forecast",
            query: [URLQueryItem(name: "months", value: "12")],
            as: Forecast.self
        )
    }

    func createTransaction(_ request: NewTransactionRequest) async throws -> Transaction {
        let body = try JSONEncoder().encode(request)
        return try await send("POST", path: "transactions", body: body, as: Transaction.self)
    }

    private func send<T: Decodable>(
        _ method: String,
        path: String,
        query: [URLQueryItem] = [],
        body: Data? = nil,
        as type: T.Type
    ) async throws -> T {
        let request = try makeRequest(method, path: path, query: query, body: body)
        return try await perform(request, as: type)
    }

    private func sendVoid(
        _ method: String,
        path: String,
        body: Data?
    ) async throws {
        let request = try makeRequest(method, path: path, query: [], body: body)
        try await performVoid(request)
    }

    private func performVoid(_ request: URLRequest) async throws {
        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch {
            throw APIError.transport(error.localizedDescription)
        }
        guard let http = response as? HTTPURLResponse else {
            throw APIError.transport("非 HTTP 响应")
        }
        guard (200..<300).contains(http.statusCode) else {
            let problem = try? decoder.decode(Problem.self, from: data)
            let detail: String
            if let text = problem?.detail, !text.isEmpty {
                detail = text
            } else {
                detail = "请求失败（\(http.statusCode)）"
            }
            throw APIError.problem(
                status: http.statusCode,
                code: problem?.code ?? "http_\(http.statusCode)",
                detail: detail
            )
        }
    }

    private func makeRequest(
        _ method: String,
        path: String,
        query: [URLQueryItem],
        body: Data?
    ) throws -> URLRequest {
        var url = baseURL
        for segment in path.split(separator: "/") {
            url.appendPathComponent(String(segment))
        }
        guard var components = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
            throw APIError.invalidBaseURL
        }
        if !query.isEmpty {
            components.queryItems = query
        }
        guard let finalURL = components.url else {
            throw APIError.invalidBaseURL
        }
        var request = URLRequest(url: finalURL)
        request.httpMethod = method
        request.timeoutInterval = 20
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if let body {
            request.httpBody = body
            request.setValue("application/json; charset=utf-8", forHTTPHeaderField: "Content-Type")
        }
        return request
    }

    private func perform<T: Decodable>(_ request: URLRequest, as type: T.Type) async throws -> T {
        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch {
            throw APIError.transport(error.localizedDescription)
        }
        guard let http = response as? HTTPURLResponse else {
            throw APIError.transport("非 HTTP 响应")
        }
        guard (200..<300).contains(http.statusCode) else {
            let problem = try? decoder.decode(Problem.self, from: data)
            let detail: String
            if let text = problem?.detail, !text.isEmpty {
                detail = text
            } else {
                detail = "请求失败（\(http.statusCode)）"
            }
            throw APIError.problem(
                status: http.statusCode,
                code: problem?.code ?? "http_\(http.statusCode)",
                detail: detail
            )
        }
        do {
            return try decoder.decode(T.self, from: data)
        } catch {
            throw APIError.decoding(error.localizedDescription)
        }
    }
}
