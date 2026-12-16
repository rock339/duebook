import SwiftUI

struct TransactionsView: View {
    @ObservedObject var model: AppModel
    @State private var showAdd = false

    private var state: AppState { model.state }

    var body: some View {
        ScrollView {
            VStack(spacing: DS.space3) {
                if !state.error.isEmpty {
                    Text(state.error)
                        .font(.system(size: DS.fontBody))
                        .foregroundStyle(DS.Colors.danger)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                if !state.notice.isEmpty {
                    Text(state.notice)
                        .font(.system(size: DS.fontBody))
                        .foregroundStyle(DS.Colors.success)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }

                summaryCard

                if state.transactions.isEmpty {
                    Text("本月还没有流水")
                        .font(.system(size: DS.fontBody))
                        .foregroundStyle(DS.Colors.textMuted)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(DS.space6)
                } else {
                    ForEach(state.transactions) { transaction in
                        TransactionCard(state: state, transaction: transaction)
                    }
                }
            }
            .padding(DS.space4)
        }
        .background(DS.Colors.bgBase)
        .navigationTitle("流水")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarLeading) {
                Button("退出") {
                    Task { await model.signOut() }
                }
            }
            ToolbarItemGroup(placement: .topBarTrailing) {
                Button {
                    Task { await model.refresh() }
                } label: {
                    Image(systemName: "arrow.clockwise")
                }
                Button {
                    showAdd = true
                } label: {
                    Image(systemName: "plus")
                }
            }
        }
        .sheet(isPresented: $showAdd) {
            AddTransactionView(state: state) { request in
                Task { await model.addTransaction(request) }
            }
        }
        .refreshable {
            await model.refresh()
        }
    }

    private var summaryCard: some View {
        let summary = state.currentSummary()
        return VStack(alignment: .leading, spacing: DS.space3) {
            Text(state.month)
                .font(.system(size: DS.fontSubtitle, weight: .medium))
                .foregroundStyle(DS.Colors.textPrimary)
            HStack(spacing: DS.space6) {
                MetricView(label: "本月支出", value: state.money(summary.expenseMinor))
                MetricView(label: "本月收入", value: state.money(summary.incomeMinor))
                MetricView(label: "本月结余", value: state.money(summary.netMinor))
            }
        }
        .dsCard()
    }
}

private struct TransactionCard: View {
    let state: AppState
    let transaction: Transaction

    private var title: String {
        if !transaction.payee.isEmpty { return transaction.payee }
        if !transaction.note.isEmpty { return transaction.note }
        return "—"
    }

    private var sign: String {
        if transaction.kind == "income" { return "+" }
        return "-"
    }

    var body: some View {
        HStack(alignment: .top, spacing: DS.space3) {
            VStack(alignment: .leading, spacing: DS.space1) {
                Text(title)
                    .font(.system(size: DS.fontSubtitle))
                    .foregroundStyle(DS.Colors.textPrimary)
                Text("\(transaction.occurredOn) · \(state.categoryName(transaction.categoryID))")
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.textMuted)
                Text("\(state.accountName(transaction.accountID)) · \(transaction.currencyCode)")
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.textSecondary)
            }
            Spacer(minLength: DS.space2)
            VStack(alignment: .trailing, spacing: DS.space1) {
                Text(sign + state.money(transaction.amountMinor, currency: transaction.currencyCode))
                    .font(.system(size: DS.fontSubtitle, weight: .medium, design: .monospaced))
                    .foregroundStyle(
                        transaction.kind == "income" ? DS.Colors.success : DS.Colors.textPrimary
                    )
                if transaction.fxPending {
                    Text("待补汇率")
                        .font(.system(size: DS.fontCaption))
                        .foregroundStyle(DS.Colors.warning)
                } else if transaction.status != "posted" {
                    Text(transaction.status == "void" ? "已作废" : transaction.status)
                        .font(.system(size: DS.fontCaption))
                        .foregroundStyle(DS.Colors.textMuted)
                }
            }
        }
        .dsCard()
    }
}
