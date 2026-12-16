import SwiftUI

struct ReportsView: View {
    @ObservedObject var model: AppModel

    private var state: AppState { model.state }

    var body: some View {
        ScrollView {
            VStack(spacing: DS.space3) {
                summaryCard
                categoryCard
                forecastCard
                forecastMonths
                Text("周期、汇率与预测口径均由服务端计算，客户端只渲染。")
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.textMuted)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(DS.space4)
        }
        .background(DS.Colors.bgBase)
        .navigationTitle("月度报表")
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

    private var summaryCard: some View {
        let summary = state.currentSummary()
        return VStack(alignment: .leading, spacing: DS.space3) {
            Text("\(state.month) · 金额以 \(state.baseCurrency) 计")
                .font(.system(size: DS.fontCaption))
                .foregroundStyle(DS.Colors.textMuted)
            HStack(spacing: DS.space6) {
                MetricView(label: "收入", value: state.money(summary.incomeMinor))
                MetricView(label: "支出", value: state.money(summary.expenseMinor))
                MetricView(label: "结余", value: state.money(summary.netMinor))
            }
        }
        .dsCard()
    }

    private var categoryCard: some View {
        VStack(alignment: .leading, spacing: DS.space3) {
            Text("分类占比")
                .font(.system(size: DS.fontSubtitle, weight: .medium))
                .foregroundStyle(DS.Colors.textPrimary)
            if state.categoryReport.isEmpty {
                Text("本月暂无支出")
                    .font(.system(size: DS.fontBody))
                    .foregroundStyle(DS.Colors.textMuted)
            } else {
                ForEach(state.categoryReport) { slice in
                    VStack(alignment: .leading, spacing: DS.space1) {
                        HStack {
                            Text(slice.name)
                                .font(.system(size: DS.fontBody))
                                .foregroundStyle(DS.Colors.textPrimary)
                            Spacer()
                            Text(state.money(slice.amountMinor))
                                .font(.system(size: DS.fontBody, design: .monospaced))
                                .foregroundStyle(DS.Colors.textSecondary)
                        }
                        ProgressView(value: Double(slice.ratio) ?? 0)
                            .tint(DS.Colors.accent)
                    }
                }
            }
        }
        .dsCard()
    }

    private var forecastCard: some View {
        VStack(alignment: .leading, spacing: DS.space2) {
            Text("未来订阅现金流")
                .font(.system(size: DS.fontSubtitle, weight: .medium))
                .foregroundStyle(DS.Colors.textPrimary)
            Text(
                "月均摊 \(state.money(state.forecast.monthlyEquivalentMinor)) · " +
                "12 个月合计 \(state.money(state.forecast.totalCommittedMinor))"
            )
            .font(.system(size: DS.fontCaption))
            .foregroundStyle(DS.Colors.textMuted)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .dsCard()
    }

    private var forecastMonths: some View {
        ForEach(state.forecast.months.prefix(6)) { month in
            HStack {
                Text(month.month)
                    .font(.system(size: DS.fontBody))
                    .foregroundStyle(DS.Colors.textPrimary)
                Spacer()
                VStack(alignment: .trailing, spacing: DS.space1) {
                    Text(state.money(month.committedMinor))
                        .font(.system(size: DS.fontSubtitle, weight: .medium, design: .monospaced))
                        .foregroundStyle(DS.Colors.textPrimary)
                    if month.trialConversionMinor > 0 {
                        Text("其中试用转付费 \(state.money(month.trialConversionMinor))")
                            .font(.system(size: DS.fontCaption))
                            .foregroundStyle(DS.Colors.warning)
                    }
                }
            }
            .dsCard()
        }
    }
}
