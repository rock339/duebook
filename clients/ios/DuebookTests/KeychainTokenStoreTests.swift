import XCTest
@testable import Duebook

final class KeychainTokenStoreTests: XCTestCase {
    private var store: KeychainTokenStore!

    override func setUp() {
        super.setUp()
        store = KeychainTokenStore(
            service: "com.duebook.tests.\(UUID().uuidString)",
            account: "unit-test"
        )
    }

    override func tearDown() {
        store.clear()
        store = nil
        super.tearDown()
    }

    func testRoundTripAndClear() throws {
        let session = Session(
            baseURL: URL(string: "https://ledger.example/api/v1")!,
            token: "secret-token",
            email: "admin@example.com"
        )

        try store.save(session)
        XCTAssertEqual(store.load(), session)
        XCTAssertEqual(store.load()?.email, "admin@example.com")

        store.clear()
        XCTAssertNil(store.load())
    }

    func testSaveOverwritesPreviousSession() throws {
        let first = Session(baseURL: URL(string: "http://one.local/api/v1")!, token: "one")
        let second = Session(baseURL: URL(string: "http://two.local/api/v1")!, token: "two")

        try store.save(first)
        try store.save(second)

        XCTAssertEqual(store.load(), second)
    }
}
