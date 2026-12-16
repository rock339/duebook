import SwiftUI

struct AccountView: View {
    @ObservedObject var model: AppModel
    @State private var currentPassword = ""
    @State private var newPassword = ""

    private var state: AppState { model.state }

    var body: some View {
        ScrollView {
            VStack(spacing: DS.space3) {
                profileCard
                passwordCard
                sessionsCard
                Button {
                    Task { await model.signOut() }
                } label: {
                    Text("退出登录")
                        .font(.system(size: DS.fontSubtitle, weight: .medium))
                        .frame(maxWidth: .infinity, minHeight: DS.touchTarget)
                }
                .buttonStyle(.bordered)
                .tint(DS.Colors.danger)
            }
            .padding(DS.space4)
        }
        .background(DS.Colors.bgBase)
        .navigationTitle("我的账户")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            await model.loadSessions()
        }
        .refreshable {
            await model.loadSessions()
        }
    }

    private var profileCard: some View {
        VStack(alignment: .leading, spacing: DS.space2) {
            Text(state.user?.displayName ?? "—")
                .font(.system(size: DS.fontSubtitle, weight: .medium))
                .foregroundStyle(DS.Colors.textPrimary)
            Text(state.user?.email ?? "—")
                .font(.system(size: DS.fontBody))
                .foregroundStyle(DS.Colors.textSecondary)
            HStack(spacing: DS.space2) {
                Text(state.user?.role == "admin" ? "管理员" : "普通用户")
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.textMuted)
                Text(state.user?.status == "active" ? "正常" : "已停用")
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(
                        state.user?.status == "active" ? DS.Colors.success : DS.Colors.danger
                    )
            }
            if !state.notice.isEmpty {
                Text(state.notice)
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.success)
            }
            if !state.error.isEmpty {
                Text(state.error)
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.danger)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .dsCard()
    }

    private var passwordCard: some View {
        VStack(alignment: .leading, spacing: DS.space2) {
            Text("修改密码")
                .font(.system(size: DS.fontSubtitle, weight: .medium))
                .foregroundStyle(DS.Colors.textPrimary)
            SecureField("当前密码", text: $currentPassword)
                .textInputAutocapitalization(.never)
                .padding(DS.space2)
                .background(DS.Colors.surfaceSubtle)
                .clipShape(RoundedRectangle(cornerRadius: DS.radius2))
            SecureField("新密码（至少 8 位）", text: $newPassword)
                .textInputAutocapitalization(.never)
                .padding(DS.space2)
                .background(DS.Colors.surfaceSubtle)
                .clipShape(RoundedRectangle(cornerRadius: DS.radius2))
            Text("修改后所有会话失效，需要重新登录。")
                .font(.system(size: DS.fontCaption))
                .foregroundStyle(DS.Colors.textMuted)
            Button("修改密码") {
                Task {
                    await model.changePassword(
                        currentPassword: currentPassword,
                        newPassword: newPassword
                    )
                    currentPassword = ""
                    newPassword = ""
                }
            }
            .buttonStyle(.borderedProminent)
            .disabled(currentPassword.isEmpty || newPassword.count < 8)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .dsCard()
    }

    private var sessionsCard: some View {
        VStack(alignment: .leading, spacing: DS.space2) {
            Text("登录会话")
                .font(.system(size: DS.fontSubtitle, weight: .medium))
                .foregroundStyle(DS.Colors.textPrimary)
            if state.sessions.isEmpty {
                Text("暂无会话")
                    .font(.system(size: DS.fontBody))
                    .foregroundStyle(DS.Colors.textMuted)
            } else {
                ForEach(state.sessions) { session in
                    VStack(alignment: .leading, spacing: DS.space1) {
                        HStack {
                            Text(shortAgent(session.userAgent))
                                .font(.system(size: DS.fontBody))
                                .foregroundStyle(DS.Colors.textPrimary)
                            if session.current {
                                Text("当前")
                                    .font(.system(size: DS.fontCaption))
                                    .foregroundStyle(DS.Colors.success)
                            }
                            Spacer()
                            Button("吊销") {
                                Task { await model.revokeSession(session) }
                            }
                            .font(.system(size: DS.fontCaption))
                            .foregroundStyle(DS.Colors.danger)
                        }
                        Text("\(session.ip) · 最近 \(shortTime(session.lastSeenAt))")
                            .font(.system(size: DS.fontCaption))
                            .foregroundStyle(DS.Colors.textMuted)
                    }
                    .padding(.vertical, DS.space1)
                    Divider()
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .dsCard()
    }

    private func shortAgent(_ value: String) -> String {
        value.count > 48 ? String(value.prefix(48)) + "…" : value
    }

    private func shortTime(_ value: String) -> String {
        value.replacingOccurrences(of: "T", with: " ").replacingOccurrences(of: "Z", with: "")
    }
}
