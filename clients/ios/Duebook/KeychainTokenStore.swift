import Foundation
import Security

struct Session: Codable, Equatable {
    let baseURL: URL
    let token: String
    var email: String? = nil
}

protocol TokenStore {
    func load() -> Session?
    func save(_ session: Session) throws
    func clear()
}

enum KeychainError: LocalizedError {
    case unexpectedStatus(OSStatus)

    var errorDescription: String? {
        switch self {
        case let .unexpectedStatus(status):
            return "Keychain 写入失败（\(status)）"
        }
    }
}

/// Stores the bearer token in the iOS Keychain; it never touches UserDefaults.
final class KeychainTokenStore: TokenStore {
    private let service: String
    private let account: String

    init(service: String = "com.duebook.app.session", account: String = "primary") {
        self.service = service
        self.account = account
    }

    func load() -> Session? {
        var query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne
        ]
        query[kSecUseAuthenticationUI as String] = kSecUseAuthenticationUISkip
        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        guard status == errSecSuccess,
              let data = item as? Data,
              let session = try? JSONDecoder().decode(Session.self, from: data) else {
            return nil
        }
        return session
    }

    func save(_ session: Session) throws {
        let data = try JSONEncoder().encode(session)
        clear()
        let attributes: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        ]
        let status = SecItemAdd(attributes as CFDictionary, nil)
        guard status == errSecSuccess else {
            throw KeychainError.unexpectedStatus(status)
        }
    }

    func clear() {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account
        ]
        SecItemDelete(query as CFDictionary)
    }
}
