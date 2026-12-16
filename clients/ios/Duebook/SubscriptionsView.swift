import SwiftUI

struct SubscriptionsView: View {
    @ObservedObject var model: AppModel

    private var state: AppState { model.state }

    var body: some View {
        ScrollView {
            VStack(spacing: DS.space3) {
                forecastCard
                if state.subscriptions.isEmpty {
                    Text("还没有订阅，可在 Web 端添加")
                        .font(.system(size: DS.fontBody))
                        .foregroundStyle(DS.Colors.textMuted)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(DS.space6)
                } else {
                    ForEach(state.subscriptions) { subscription in
                        SubscriptionCard(state: state, subscription: subscription)
                    }
                }
            }
            .padding(DS.space4)
        }
        .background(DS.Colors.bgBase)
        .navigationTitle("订阅")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    Task { await model.refresh() }
                } label: {
                    Image(systemName: "arrow.clockwise")
                }
            }
        }
        .refreshable {
            await model.refresh()
        }
    }

    private var forecastCard: some View {
        VStack(alignment: .leading, spacing: DS.space3) {
            HStack(spacing: DS.space6) {
                MetricView(
                    label: "月均摊",
                    value: state.money(state.forecast.monthlyEquivalentMinor)
                )
                MetricView(
                    label: "未来 12 个月",
                    value: state.money(state.forecast.totalCommittedMinor)
                )
                MetricView(label: "订阅数", value: "\(state.subscriptions.count)")
            }
            if !state.forecast.assumption.isEmpty {
                Text(state.forecast.assumption)
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.textMuted)
            }
        }
        .dsCard()
    }
}

private struct SubscriptionCard: View {
    let state: AppState
    let subscription: Subscription

    private var statusText: String {
        switch subscription.status {
        case "active": return "进行中"
        case "trial": return "试用中"
        case "paused": return "已暂停"
        case "canceled": return "已取消"
        case "ended": return "已结束"
        case "archived": return "已归档"
        default: return subscription.status
        }
    }

    private var statusColor: Color {
        switch subscription.status {
        case "active": return DS.Colors.success
        case "trial": return DS.Colors.accent
        default: return DS.Colors.textMuted
        }
    }

    var body: some View {
        HStack(alignment: .top, spacing: DS.space3) {
            VStack(alignment: .leading, spacing: DS.space1) {
                Text(subscription.name)
                    .font(.system(size: DS.fontSubtitle))
                    .foregroundStyle(DS.Colors.textPrimary)
                Text(
                    subscription.vendor.isEmpty
                        ? state.categoryName(subscription.categoryID)
                        : subscription.vendor
                )
                .font(.system(size: DS.fontCaption))
                .foregroundStyle(DS.Colors.textMuted)
                Text("下次扣费 \(subscription.nextDueDate ?? "—")")
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.textSecondary)
            }
            Spacer(minLength: DS.space2)
            VStack(alignment: .trailing, spacing: DS.space1) {
                Text(state.money(subscription.amountMinor, currency: subscription.currencyCode))
                    .font(.system(size: DS.fontSubtitle, weight: .medium, design: .monospaced))
                    .foregroundStyle(DS.Colors.textPrimary)
                Text(state.cycleLabel(subscription))
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.textMuted)
                Text(statusText)
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(statusColor)
            }
        }
        .dsCard()
    }
}
