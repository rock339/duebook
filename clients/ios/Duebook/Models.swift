import Foundation

// MARK: - Contract models (docs/api.md)

struct Meta: Decodable {
    let nextCursor: String
    let hasMore: Bool

    enum CodingKeys: String, CodingKey {
        case nextCursor = "next_cursor"
        case hasMore = "has_more"
    }
}

struct ListEnvelope<T: Decodable>: Decodable {
    let data: [T]
    let meta: Meta
}

struct Ledger: Decodable {
    let id: String
    let name: String
    let baseCurrency: String
    let timezone: String
    let version: Int64

    enum CodingKeys: String, CodingKey {
        case id, name, timezone, version
        case baseCurrency = "base_currency"
    }
}

struct Account: Decodable, Identifiable {
    let id: String
    let name: String
    let type: String
    let currencyCode: String
    let openingBalanceMinor: Int64
    let balanceMinor: Int64
    let version: Int64

    enum CodingKeys: String, CodingKey {
        case id, name, type, version
        case currencyCode = "currency_code"
        case openingBalanceMinor = "opening_balance_minor"
        case balanceMinor = "balance_minor"
    }
}

struct Category: Decodable, Identifiable {
    let id: String
    let name: String
    let kind: String
    let parentID: String?
    let icon: String
    let version: Int64

    enum CodingKeys: String, CodingKey {
        case id, name, kind, icon, version
        case parentID = "parent_id"
    }
}

struct Currency: Decodable, Identifiable {
    var id: String { code }
    let code: String
    let name: String
    let symbol: String
    let exponent: Int
}

struct Transaction: Decodable, Identifiable {
    let id: String
    let kind: String
    let accountID: String
    let amountMinor: Int64
    let currencyCode: String
    let categoryID: String?
    let payee: String
    let note: String
    let occurredOn: String
    let status: String
    let fxPending: Bool
    let baseAmountMinor: Int64
    let version: Int64

    enum CodingKeys: String, CodingKey {
        case id, kind, payee, note, status, version
        case accountID = "account_id"
        case amountMinor = "amount_minor"
        case currencyCode = "currency_code"
        case categoryID = "category_id"
        case occurredOn = "occurred_on"
        case fxPending = "fx_pending"
        case baseAmountMinor = "base_amount_minor"
    }
}

struct Subscription: Decodable, Identifiable {
    let id: String
    let name: String
    let vendor: String
    let categoryID: String
    let accountID: String
    let currencyCode: String
    let amountMinor: Int64
    let cycleUnit: String
    let cycleInterval: Int
    let nextDueDate: String?
    let status: String
    let autoRenew: Bool
    let version: Int64

    enum CodingKeys: String, CodingKey {
        case id, name, vendor, status, version
        case categoryID = "category_id"
        case accountID = "account_id"
        case currencyCode = "currency_code"
        case amountMinor = "amount_minor"
        case cycleUnit = "cycle_unit"
        case cycleInterval = "cycle_interval"
        case nextDueDate = "next_due_date"
        case autoRenew = "auto_renew"
    }
}

struct SummaryBucket: Decodable, Identifiable {
    var id: String { bucket }
    let bucket: String
    let incomeMinor: Int64
    let expenseMinor: Int64
    let netMinor: Int64

    enum CodingKeys: String, CodingKey {
        case bucket
        case incomeMinor = "income_minor"
        case expenseMinor = "expense_minor"
        case netMinor = "net_minor"
    }
}

struct CategorySlice: Decodable, Identifiable {
    var id: String { categoryID }
    let categoryID: String
    let name: String
    let amountMinor: Int64
    let ratio: String

    enum CodingKeys: String, CodingKey {
        case name, ratio
        case categoryID = "category_id"
        case amountMinor = "amount_minor"
    }
}

struct ForecastMonth: Decodable, Identifiable {
    var id: String { month }
    let month: String
    let committedMinor: Int64
    let trialConversionMinor: Int64

    enum CodingKeys: String, CodingKey {
        case month
        case committedMinor = "committed_minor"
        case trialConversionMinor = "trial_conversion_minor"
    }
}

struct Forecast: Decodable {
    let currency: String
    let monthlyEquivalentMinor: Int64
    let months: [ForecastMonth]
    let totalCommittedMinor: Int64
    let assumption: String

    enum CodingKeys: String, CodingKey {
        case currency, months, assumption
        case monthlyEquivalentMinor = "monthly_equivalent_minor"
        case totalCommittedMinor = "total_committed_minor"
    }
}

struct Problem: Decodable {
    let type: String?
    let title: String?
    let status: Int?
    let code: String?
    let detail: String?
    let requestID: String?

    enum CodingKeys: String, CodingKey {
        case type, title, status, code, detail
        case requestID = "request_id"
    }
}

struct User: Decodable, Identifiable {
    let id: String
    let email: String
    let displayName: String
    let role: String
    let status: String
    let ledgerID: String
    let version: Int64

    enum CodingKeys: String, CodingKey {
        case id, email, role, status, version
        case displayName = "display_name"
        case ledgerID = "ledger_id"
    }
}

struct AuthResponse: Decodable {
    let token: String
    let expiresAt: String
    let sessionID: String
    let user: User

    enum CodingKeys: String, CodingKey {
        case token, user
        case expiresAt = "expires_at"
        case sessionID = "session_id"
    }
}

struct CurrentUserResponse: Decodable {
    let user: User
    let sessionID: String
    let bootstrap: Bool

    enum CodingKeys: String, CodingKey {
        case user, bootstrap
        case sessionID = "session_id"
    }
}

struct LoginSession: Decodable, Identifiable {
    let id: String
    let userID: String
    let userAgent: String
    let ip: String
    let createdAt: String
    let lastSeenAt: String
    let expiresAt: String
    let current: Bool

    enum CodingKeys: String, CodingKey {
        case id, ip, current
        case userID = "user_id"
        case userAgent = "user_agent"
        case createdAt = "created_at"
        case lastSeenAt = "last_seen_at"
        case expiresAt = "expires_at"
    }
}

struct LoginRequest: Encodable {
    let email: String
    let password: String
}

struct ChangePasswordRequest: Encodable {
    let currentPassword: String
    let newPassword: String

    enum CodingKeys: String, CodingKey {
        case currentPassword = "current_password"
        case newPassword = "new_password"
    }
}

struct NewTransactionRequest: Encodable {
    let kind: String
    let accountID: String
    let amountMinor: Int64
    let categoryID: String?
    let payee: String
    let note: String
    let occurredOn: String

    enum CodingKeys: String, CodingKey {
        case kind, payee, note
        case accountID = "account_id"
        case amountMinor = "amount_minor"
        case categoryID = "category_id"
        case occurredOn = "occurred_on"
    }
}

// MARK: - Money helpers

func parseAmountMinor(_ input: String, exponent: Int) -> Int64? {
    let trimmed = input.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !trimmed.isEmpty,
          let decimal = Decimal(string: trimmed, locale: Locale(identifier: "en_US_POSIX")),
          decimal > 0 else {
        return nil
    }
    var scaled = decimal * pow10(exponent)
    var rounded = Decimal()
    NSDecimalRound(&rounded, &scaled, 0, .plain)
    let number = NSDecimalNumber(decimal: rounded)
    guard number != NSDecimalNumber.notANumber else { return nil }
    let value = number.int64Value
    guard value > 0, Decimal(value) == rounded else { return nil }
    return value
}

func formatMinor(_ minor: Int64, exponent: Int) -> String {
    let value = Decimal(minor) / pow10(exponent)
    let formatter = NumberFormatter()
    formatter.numberStyle = .decimal
    formatter.locale = Locale(identifier: "zh_CN")
    formatter.minimumFractionDigits = exponent
    formatter.maximumFractionDigits = exponent
    let number = NSDecimalNumber(decimal: value)
    return formatter.string(from: number) ?? number.stringValue
}

private func pow10(_ exponent: Int) -> Decimal {
    Decimal(sign: .plus, exponent: exponent, significand: 1)
}
