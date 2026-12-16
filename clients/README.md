# 三端客户端

Web、Android、iOS 共用同一套 `/api/v1` 契约（[docs/api.md](../docs/api.md)）与 Bearer 令牌。周期、汇率、预算、订阅预测全部由 Go 服务端计算，客户端只做请求、状态同步与渲染，不在本地重算规则。

```
clients/
├── android/                 # Kotlin + Jetpack Compose，Gradle 工程
│   ├── app/src/main/java/com/duebook/app/
│   │   ├── data/            # 契约模型、HttpURLConnection 请求层、仓库、令牌存储
│   │   └── ui/              # 登录、流水、记一笔、订阅、月度报表、设计 token
│   ├── app/src/test/        # JVM 单测 + Robolectric Compose UI 测试
│   └── app/src/androidTest/ # 真机/模拟器 Compose UI 测试
└── ios/                     # SwiftUI + URLSession + Keychain，Xcode 工程
    ├── Duebook/             # 视图、网络层、AppModel、设计 token
    ├── DuebookTests/        # XCTest（URLProtocol 桩、仓库、金额、Keychain）
    └── Duebook.xcodeproj    # app + 单测 target 与共享 scheme
```

## 共用约定

| 主题 | 约定 |
|---|---|
| 认证 | 所有数据请求带 `Authorization: Bearer <token>`；登录即 `GET /ledger` 校验令牌 |
| 错误 | 解析 `application/problem+json` 的 `code` / `detail`，直接展示 `detail`，不自行翻译错误码 |
| 金额 | 只提交 `amount_minor` 整数；币种与小数位来自 `/currencies` 的 `exponent` |
| 并发 | 更新/删除必须带 `If-Match: "<version>"`；`412` 表示缺少版本，`409` 表示版本过期 |
| 幂等 | 创建类请求由客户端生成 UUIDv7 `id`，重试不会产生重复行 |
| 日期 | 业务日期 `YYYY-MM-DD`，月份查询使用当月首末日（服务端按月过滤） |
| 服务端计算 | 订阅周期、汇率、报表、预测不在客户端实现 |
| 设计变量 | 两端各自把 Web 的 `--ds-*` 映射为原生 token（颜色、4/8/12/16/24 间距、8/12/16 圆角）；不使用玻璃拟态、装饰性渐变或 3D 效果 |

令牌存储：Android 使用 `EncryptedSharedPreferences`（AES-256-GCM 主密钥），iOS 使用 Keychain（`kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly`）。令牌不写日志、不进入 `UserDefaults`。

## Web（现有基线）

Web 仍是功能与验收基线：`web/index.html` + `web/app.js` + `web/styles.css`，Vue 3 本地 vendored，无构建步骤、无第三方 UI 库。本轮没有改动 Web 运行时代码。

新增测试在 `web/tests/`，使用 **Vitest + jsdom + Testing Library**，直接执行真实的 `web/app.js` 并使用按契约构造的假 API（`fetch` 桩），覆盖：

1. 保存 Bearer 令牌并以新令牌重新加载；
2. 记一笔：金额换算为最小单位，提交账户、分类、日期、商家；
3. 创建订阅：币种跟随支付账户、首次扣费日、周期；
4. 账单导入预览：multipart 上传、预览行与「可导入/重复」状态渲染；
5. 报表页：并行加载趋势、分类同比、订阅年化、现金流并渲染。

```bash
npm install
npm run test:web
```

## Android

技术栈：Kotlin 2.0.21、Jetpack Compose（Material 3，无第三方 UI 库）、Gradle 8.9、AGP 8.7.3、`minSdk 26` / `targetSdk 35`。网络层使用 `HttpURLConnection` + `kotlinx.serialization`，不引 OkHttp。

实现范围：

- 登录：服务地址（自动补 `/api/v1`）+ Bearer 令牌，先请求 `/ledger` 校验；令牌加密落盘。令牌可以是由 Web/`/auth/login` 取得的会话令牌，也可以是 `/api-tokens` 创建的长期令牌；账户注册、改密与找回在 Web 端完成。
- 流水：按月查询 `/transactions`，展示分类、账户、金额、待补汇率；汇总来自 `/reports/summary`；
- 记一笔：支出/收入、金额（按账户币种转最小单位）、账户、分类、日期、商家，`POST /transactions` 后重新同步；
- 订阅：`/subscriptions` 列表与 `/reports/subscriptions/forecast` 月均摊/12 个月合计；
- 月度报表：收入/支出/结余、分类占比（`/reports/categories`）、未来订阅现金流。

目录分工：

- `data/Models.kt`：与 `docs/api.md` 一一对应的 JSON 模型；
- `data/HttpLedgerApi.kt`：唯一请求层，负责 URL、Bearer、JSON、problem+json → `ApiException`；
- `data/LedgerRepository.kt`：会话与同步编排，`StateFlow<AppUiState>` 驱动 UI；
- `data/TokenStore.kt`：令牌抽象 + 加密实现；
- `ui/`：`LoginScreen`、`TransactionsScreen`（含记一笔对话框）、`SubscriptionsScreen`、`ReportsScreen`、`DuebookRoot`；
- `ui/theme/Theme.kt`：`DuebookTokens` / `DuebookPalette`，对应 Web 的 `--ds-*`。

构建（本机已验证）：

```bash
export JAVA_HOME=/path/to/jdk17          # Android Gradle Plugin 8.x 要求 JDK 17
export ANDROID_HOME=/path/to/android-sdk # 需 platform-tools、platforms;android-35、build-tools;35.0.0
cd clients/android
./gradlew :app:assembleDebug
# 产物：app/build/outputs/apk/debug/app-debug.apk
```

测试：

```bash
./gradlew :app:testDebugUnitTest          # JVM 单测 + Robolectric Compose UI 测试
./gradlew :app:connectedDebugAndroidTest  # 需真机或模拟器（当前环境无 /dev/kvm）
./gradlew :app:assembleDebugAndroidTest   # 只编译 instrumented 测试，不运行
```

- 请求层单测使用 MockWebServer，验证 Bearer、月份查询边界、创建交易请求体、problem+json 映射；
- 仓库单测使用假 API/假 TokenStore，验证登录后全量同步、记账后刷新、失败保持未登录、退出清理会话；
- Compose UI 测试用 Robolectric 跑登录提交、记一笔金额/账户/分类、流水渲染与空状态；
- `androidTest` 另有同一组 Compose 断言，供真机/模拟器执行。

已知限制：

- Debug 构建允许明文 HTTP（自托管局域网调试）；Release 未放开 cleartext，需 HTTPS。
- 未实现订阅创建/编辑、导入、提醒；这些仍以 Web 为入口。订阅与分类的本地缓存未做，断网时展示上次内存状态。
- 未做多账本切换（服务端当前固定 `ledger_default`）。

## iOS

技术栈：SwiftUI、URLSession（async/await）、Keychain、iOS 17+，无第三方依赖。

实现范围：邮箱 + 密码登录（`POST /auth/login` 换会话令牌）、流水列表、记一笔、订阅列表与预测、月度报表、我的账户（改密、会话列表与吊销、登出）。Keychain 保存 `baseURL + session token + email`；任何数据请求返回 401 时自动清理会话并回到登录页。注册、找回密码与管理后台仍在 Web 端。

目录分工：

- `APIClient.swift`：`LedgerAPI` 协议 + URLSession 实现、登录/会话/改密、URL 归一化、月份边界、problem+json 映射；
- `KeychainTokenStore.swift`：`TokenStore` 协议与 Keychain 实现（baseURL、令牌、邮箱）；
- `AppModel.swift`：`@MainActor ObservableObject`，会话恢复、登录、同步、记账、401 自动回登录；
- `Models.swift`：Codable 契约模型与金额换算；
- `DesignTokens.swift`：`DS` 设计 token 与卡片样式；
- 视图：`RootView` / `LoginView` / `TransactionsView` / `AddTransactionView` / `SubscriptionsView` / `ReportsView` / `AccountView`。

在 macOS 上构建与测试：

```bash
open clients/ios/Duebook.xcodeproj
# Xcode 16+，选择 Duebook scheme，配置签名 Team 后运行

xcodebuild -project clients/ios/Duebook.xcodeproj \
  -scheme Duebook \
  -destination 'platform=iOS Simulator,name=iPhone 16' \
  test
```

XCTest 覆盖：URL 归一化与月份边界、Bearer 请求头、交易查询参数、创建交易请求体、登录请求体与会话解码、`/auth/me` 与会话列表、改密/吊销请求、problem+json → `APIError`、AppModel 登录/同步/记账/登出/401 回登录/会话与改密、金额换算、Keychain 写入读取覆盖与清除。

状态：源码、Xcode 工程与共享 scheme 已写全，但**本环境为 Linux，无 Xcode/SwiftUI SDK，未编译、未执行 XCTest**。需要在 macOS 上完成编译与测试后才能宣称可用。`Info.plist` 中的 `NSAllowsArbitraryLoads` 仅为自托管局域网调试，发布前应改为 HTTPS 并删除该例外。

## 测试矩阵

| 端 | 测试 | 命令 | 本环境结果 |
|---|---|---|---|
| 后端 | httptest API 测试（账户、交易、订阅、幂等、If-Match、跨账本隔离、报表） | `go test ./internal/api ./cmd/server` | 通过，见根 README |
| Web | Vitest + Testing Library（5 个场景） | `npm run test:web` | 5/5 通过 |
| Android | JVM 单测 + Robolectric Compose UI | `./gradlew :app:testDebugUnitTest` | 20/20 通过（请求层 6、仓库 5、金额 3、Compose 6） |
| Android | instrumented Compose UI | `./gradlew :app:connectedDebugAndroidTest` | 未执行：无 `/dev/kvm`，无真机；源码已随 `assembleDebugAndroidTest` 编译 |
| iOS | XCTest | `xcodebuild ... test` | 未执行：Linux 无 Xcode；15/15 Swift 文件通过 `swiftc -parse`，21 个 XCTest 方法待编译执行 |
