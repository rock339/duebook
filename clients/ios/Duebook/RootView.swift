import SwiftUI

struct RootView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        Group {
            if model.state.signedIn {
                TabView {
                    NavigationStack {
                        TransactionsView(model: model)
                    }
                    .tabItem { Label("流水", systemImage: "list.bullet") }

                    NavigationStack {
                        SubscriptionsView(model: model)
                    }
                    .tabItem { Label("订阅", systemImage: "creditcard") }

                    NavigationStack {
                        ReportsView(model: model)
                    }
                    .tabItem { Label("报表", systemImage: "chart.bar") }

                    NavigationStack {
                        AccountView(model: model)
                    }
                    .tabItem { Label("我的", systemImage: "person") }
                }
            } else {
                LoginView(model: model)
            }
        }
        .tint(DS.Colors.accent)
        .task {
            if model.state.signedIn {
                await model.refresh()
            }
        }
    }
}

struct LoginView: View {
    @ObservedObject var model: AppModel
    @State private var baseURL = ""
    @State private var email = ""
    @State private var password = ""

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: DS.space4) {
                Text("Duebook")
                    .font(.system(size: DS.fontDisplay, weight: .semibold))
                    .foregroundStyle(DS.Colors.textPrimary)
                Text("记账与订阅 · 自托管")
                    .font(.system(size: DS.fontSubtitle))
                    .foregroundStyle(DS.Colors.textSecondary)

                if !model.state.error.isEmpty {
                    Text(model.state.error)
                        .font(.system(size: DS.fontBody))
                        .foregroundStyle(DS.Colors.danger)
                }

                VStack(alignment: .leading, spacing: DS.space1) {
                    Text("服务地址")
                        .font(.system(size: DS.fontCaption))
                        .foregroundStyle(DS.Colors.textSecondary)
                    TextField("http://localhost:8080", text: $baseURL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                        .padding(DS.space3)
                        .background(DS.Colors.surface)
                        .clipShape(RoundedRectangle(cornerRadius: DS.radius2))
                        .overlay(
                            RoundedRectangle(cornerRadius: DS.radius2)
                                .stroke(DS.Colors.border, lineWidth: DS.borderWidth)
                        )
                    Text("可省略 /api/v1，客户端会自动补全")
                        .font(.system(size: DS.fontCaption))
                        .foregroundStyle(DS.Colors.textMuted)
                }

                VStack(alignment: .leading, spacing: DS.space1) {
                    Text("邮箱")
                        .font(.system(size: DS.fontCaption))
                        .foregroundStyle(DS.Colors.textSecondary)
                    TextField("you@example.com", text: $email)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.emailAddress)
                        .padding(DS.space3)
                        .background(DS.Colors.surface)
                        .clipShape(RoundedRectangle(cornerRadius: DS.radius2))
                        .overlay(
                            RoundedRectangle(cornerRadius: DS.radius2)
                                .stroke(DS.Colors.border, lineWidth: DS.borderWidth)
                        )
                }

                VStack(alignment: .leading, spacing: DS.space1) {
                    Text("密码")
                        .font(.system(size: DS.fontCaption))
                        .foregroundStyle(DS.Colors.textSecondary)
                    SecureField("至少 8 位", text: $password)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .padding(DS.space3)
                        .background(DS.Colors.surface)
                        .clipShape(RoundedRectangle(cornerRadius: DS.radius2))
                        .overlay(
                            RoundedRectangle(cornerRadius: DS.radius2)
                                .stroke(DS.Colors.border, lineWidth: DS.borderWidth)
                        )
                }

                Button {
                    Task {
                        await model.signIn(
                            baseURLText: baseURL,
                            email: email,
                            password: password
                        )
                    }
                } label: {
                    Text(model.signingIn ? "登录中…" : "登录")
                        .font(.system(size: DS.fontSubtitle, weight: .medium))
                        .frame(maxWidth: .infinity, minHeight: DS.touchTarget)
                }
                .buttonStyle(.borderedProminent)
                .disabled(model.signingIn || baseURL.isEmpty || email.isEmpty || password.isEmpty)

                Text("会话令牌保存在系统 Keychain；注册、找回密码与管理后台在 Web 端完成。")
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.textMuted)
            }
            .padding(DS.space6)
        }
        .background(DS.Colors.bgBase)
        .onAppear {
            if baseURL.isEmpty {
                baseURL = model.state.baseURLText
            }
        }
    }
}
