import XCTest
@testable import Duebook

final class StubURLProtocol: URLProtocol {
    static var handler: ((URLRequest) throws -> (HTTPURLResponse, Data))?

    override class func canInit(with request: URLRequest) -> Bool { true }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        guard let handler = Self.handler else {
            client?.urlProtocol(self, didFailWithError: URLError(.badServerResponse))
            return
        }
        do {
            let (response, data) = try handler(request)
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: data)
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }

    override func stopLoading() {}
}

extension URLRequest {
    var capturedBody: Data? {
        if let httpBody {
            return httpBody
        }
        guard let stream = httpBodyStream else { return nil }
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 1024)
        while stream.hasBytesAvailable {
            let read = stream.read(&buffer, maxLength: buffer.count)
            if read <= 0 { break }
            data.append(buffer, count: read)
        }
        return data
    }
}

private func jsonResponse(
    for request: URLRequest,
    status: Int = 200,
    body: String
) -> (HTTPURLResponse, Data) {
    let response = HTTPURLResponse(
        url: request.url ?? URL(string: "http://ledger.local")!,
        statusCode: status,
        httpVersion: nil,
        headerFields: ["Content-Type": "application/json; charset=utf-8"]
    )!
    return (response, Data(body.utf8))
}

final class APIClientTests: XCTestCase {
    private var session: URLSession!

    override func setUp() {
        super.setUp()
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [StubURLProtocol.self]
        session = URLSession(configuration: configuration)
    }

    override func tearDown() {
        StubURLProtocol.handler = nil
        session = nil
        super.tearDown()
    }

    private func api(token: String = "test-token") -> APIClient {
        APIClient(
            baseURL: URL(string: "http://ledger.local/api/v1")!,
            token: token,
            session: session
        )
    }

    func testNormalizeBaseURL() {
        XCTAssertEqual(
            APIClient.normalizeBaseURL("ledger.local:8080")?.absoluteString,
            "http://ledger.local:8080/api/v1"
        )
        XCTAssertEqual(
            APIClient.normalizeBaseURL("https://ledger.example/api/v1/")?.absoluteString,
            "https://ledger.example/api/v1"
        )
        XCTAssertNil(APIClient.normalizeBaseURL("   "))
    }

    func testMonthBounds() {
        XCTAssertEqual(APIClient.monthBounds("2026-02")?.start, "2026-02-01")
        XCTAssertEqual(APIClient.monthBounds("2026-02")?.end, "2026-02-28")
        XCTAssertEqual(APIClient.monthBounds("2026-12")?.end, "2026-12-31")
        XCTAssertNil(APIClient.monthBounds("2026/12"))
    }

    func testLedgerSendsBearerToken() async throws {
        var captured: URLRequest?
        StubURLProtocol.handler = { request in
            captured = request
            return jsonResponse(
                for: request,
                body: """
                {"id":"ledger_default","name":"我的账本","base_currency":"CNY",
                "timezone":"Asia/Shanghai","version":1}
                """
            )
        }

        let ledger = try await api().ledger()

        XCTAssertEqual(ledger.name, "我的账本")
        XCTAssertEqual(ledger.baseCurrency, "CNY")
        XCTAssertEqual(captured?.value(forHTTPHeaderField: "Authorization"), "Bearer test-token")
        XCTAssertEqual(captured?.url?.path, "/api/v1/ledger")
    }

    func testTransactionsUseMonthBoundsAndLimit() async throws {
        var captured: URLRequest?
        StubURLProtocol.handler = { request in
            captured = request
            return jsonResponse(
                for: request,
                body: """
                {"data":[{"id":"tx_1","kind":"expense","account_id":"acc_cash",
                "amount_minor":1250,"currency_code":"CNY","category_id":"cat_food",
                "payee":"咖啡","note":"","occurred_on":"2026-12-15","status":"posted",
                "fx_pending":false,"base_amount_minor":1250,"version":1}],
                "meta":{"next_cursor":"","has_more":false}}
                """
            )
        }

        let transactions = try await api().transactions(month: "2026-02")

        XCTAssertEqual(transactions.count, 1)
        XCTAssertEqual(transactions.first?.amountMinor, 1250)
        let components = URLComponents(url: try XCTUnwrap(captured?.url), resolvingAgainstBaseURL: false)
        let items = Dictionary(uniqueKeysWithValues: (components?.queryItems ?? []).map { ($0.name, $0.value ?? "") })
        XCTAssertEqual(items["from"], "2026-02-01")
        XCTAssertEqual(items["to"], "2026-02-28")
        XCTAssertEqual(items["limit"], "200")
    }

    func testCreateTransactionEncodesDocumentedFields() async throws {
        var captured: URLRequest?
        StubURLProtocol.handler = { request in
            captured = request
            return jsonResponse(
                for: request,
                status: 201,
                body: """
                {"id":"tx_new","kind":"expense","account_id":"acc_cash",
                "amount_minor":1250,"currency_code":"CNY","category_id":"cat_food",
                "payee":"咖啡","note":"","occurred_on":"2026-12-15","status":"posted",
                "fx_pending":false,"base_amount_minor":1250,"version":1}
                """
            )
        }

        let request = NewTransactionRequest(
            kind: "expense",
            accountID: "acc_cash",
            amountMinor: 1250,
            categoryID: "cat_food",
            payee: "咖啡",
            note: "",
            occurredOn: "2026-12-15"
        )
        let created = try await api().createTransaction(request)

        XCTAssertEqual(created.id, "tx_new")
        XCTAssertEqual(captured?.httpMethod, "POST")
        XCTAssertEqual(captured?.url?.path, "/api/v1/transactions")
        let body = try JSONSerialization.jsonObject(with: try XCTUnwrap(captured?.capturedBody))
        let object = try XCTUnwrap(body as? [String: Any])
        XCTAssertEqual(object["kind"] as? String, "expense")
        XCTAssertEqual(object["account_id"] as? String, "acc_cash")
        XCTAssertEqual(object["amount_minor"] as? Int, 1250)
        XCTAssertEqual(object["category_id"] as? String, "cat_food")
        XCTAssertEqual(object["occurred_on"] as? String, "2026-12-15")
    }

    func testLoginSendsCredentialsAndDecodesSession() async throws {
        var captured: URLRequest?
        StubURLProtocol.handler = { request in
            captured = request
            return jsonResponse(
                for: request,
                status: 200,
                body: """
                {"token":"fs_sess_abc","expires_at":"2027-01-14T00:00:00Z",
                "session_id":"sess_1","user":{"id":"usr_1","email":"admin@example.com",
                "display_name":"Admin","role":"admin","status":"active",
                "ledger_id":"ledger_default","version":1}}
                """
            )
        }

        let result = try await api(token: "").login(
            email: "admin@example.com",
            password: "password123"
        )

        XCTAssertEqual(result.token, "fs_sess_abc")
        XCTAssertEqual(result.user.role, "admin")
        XCTAssertEqual(captured?.url?.path, "/api/v1/auth/login")
        let body = try JSONSerialization.jsonObject(with: try XCTUnwrap(captured?.capturedBody))
        let object = try XCTUnwrap(body as? [String: Any])
        XCTAssertEqual(object["email"] as? String, "admin@example.com")
        XCTAssertEqual(object["password"] as? String, "password123")
    }

    func testCurrentUserAndSessions() async throws {
        StubURLProtocol.handler = { request in
            if request.url?.path.hasSuffix("/auth/me") == true {
                return jsonResponse(
                    for: request,
                    body: """
                    {"user":{"id":"usr_1","email":"admin@example.com","display_name":"Admin",
                    "role":"admin","status":"active","ledger_id":"ledger_default","version":1},
                    "session_id":"sess_1","bootstrap":false}
                    """
                )
            }
            return jsonResponse(
                for: request,
                body: """
                {"data":[{"id":"sess_1","user_id":"usr_1","user_agent":"iPhone","ip":"127.0.0.1",
                "created_at":"2026-12-15T00:00:00Z","last_seen_at":"2026-12-15T01:00:00Z",
                "expires_at":"2027-01-14T00:00:00Z","current":true}],
                "meta":{"total":1}}
                """
            )
        }

        let client = api()
        let profile = try await client.currentUser()
        XCTAssertEqual(profile.user.email, "admin@example.com")
        let sessions = try await client.sessions()
        XCTAssertEqual(sessions.count, 1)
        XCTAssertTrue(sessions[0].current)
        XCTAssertEqual(sessions[0].userAgent, "iPhone")
    }

    func testChangePasswordAndRevokeSessionSendRequests() async throws {
        var requests: [URLRequest] = []
        StubURLProtocol.handler = { request in
            requests.append(request)
            return jsonResponse(for: request, status: 204, body: "")
        }

        let client = api()
        try await client.changePassword(currentPassword: "old", newPassword: "newpassword")
        try await client.revokeSession(id: "sess_1")

        XCTAssertEqual(requests.count, 2)
        XCTAssertEqual(requests[0].httpMethod, "POST")
        XCTAssertEqual(requests[0].url?.path, "/api/v1/auth/password")
        XCTAssertEqual(requests[1].httpMethod, "DELETE")
        XCTAssertEqual(requests[1].url?.path, "/api/v1/auth/sessions/sess_1")
    }

    func testProblemJSONBecomesAPIError() async {
        StubURLProtocol.handler = { request in
            jsonResponse(
                for: request,
                status: 409,
                body: """
                {"type":"https://ledger.local/errors/price_version_overlap",
                "title":"Conflict","status":409,"code":"price_version_overlap",
                "detail":"effective_from already exists","request_id":"req_1"}
                """
            )
        }

        do {
            _ = try await api().ledger()
            XCTFail("expected APIError")
        } catch let error as APIError {
            guard case let .problem(status, code, detail) = error else {
                return XCTFail("unexpected error \(error)")
            }
            XCTAssertEqual(status, 409)
            XCTAssertEqual(code, "price_version_overlap")
            XCTAssertEqual(detail, "effective_from already exists")
        } catch {
            XCTFail("unexpected error \(error)")
        }
    }
}
