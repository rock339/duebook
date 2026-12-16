import SwiftUI

struct AddTransactionView: View {
    let state: AppState
    let onSubmit: (NewTransactionRequest) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var kind = "expense"
    @State private var amount = ""
    @State private var accountID: String
    @State private var categoryID: String?
    @State private var occurredOn = Date()
    @State private var payee = ""

    init(state: AppState, onSubmit: @escaping (NewTransactionRequest) -> Void) {
        self.state = state
        self.onSubmit = onSubmit
        _accountID = State(initialValue: state.accounts.first?.id ?? "")
    }

    private var filteredCategories: [Category] {
        state.categories.filter { $0.kind == kind }
    }

    private var selectedAccount: Account? {
        state.accounts.first(where: { $0.id == accountID })
    }

    private var amountMinor: Int64? {
        parseAmountMinor(amount, exponent: state.exponent(for: selectedAccount?.currencyCode))
    }

    private var dateString: String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyy-MM-dd"
        return formatter.string(from: occurredOn)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Picker("类型", selection: $kind) {
                        Text("支出").tag("expense")
                        Text("收入").tag("income")
                    }
                    .pickerStyle(.segmented)
                    .onChange(of: kind) { _, _ in
                        categoryID = nil
                    }

                    TextField(
                        "金额（\(selectedAccount?.currencyCode ?? state.baseCurrency)）",
                        text: $amount
                    )
                    .keyboardType(.decimalPad)

                    if !amount.isEmpty && amountMinor == nil {
                        Text("请输入有效金额")
                            .font(.system(size: DS.fontCaption))
                            .foregroundStyle(DS.Colors.danger)
                    }

                    Picker("账户", selection: $accountID) {
                        ForEach(state.accounts) { account in
                            Text(account.name).tag(account.id)
                        }
                    }

                    Picker("分类", selection: $categoryID) {
                        Text("未分类").tag(String?.none)
                        ForEach(filteredCategories) { category in
                            Text(category.name).tag(Optional(category.id))
                        }
                    }

                    DatePicker("日期", selection: $occurredOn, displayedComponents: .date)

                    TextField("商家 / 备注", text: $payee)
                }
            }
            .scrollContentBackground(.hidden)
            .background(DS.Colors.bgBase)
            .navigationTitle("记一笔")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        guard let minor = amountMinor,
                              let request = makeRequest(amountMinor: minor) else { return }
                        onSubmit(request)
                        dismiss()
                    }
                    .disabled(amountMinor == nil || accountID.isEmpty)
                }
            }
        }
    }

    private func makeRequest(amountMinor: Int64) -> NewTransactionRequest? {
        guard !accountID.isEmpty else { return nil }
        return NewTransactionRequest(
            kind: kind,
            accountID: accountID,
            amountMinor: amountMinor,
            categoryID: categoryID,
            payee: payee,
            note: "",
            occurredOn: dateString
        )
    }
}
