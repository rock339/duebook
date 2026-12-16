# iOS / Android 原生构建链评估（2026-12-15）

结论先行：**当前环境两者都不可构建**。iOS 受平台限制（Linux 无法安装 Xcode）；Android 缺 JDK、Android SDK 与 Gradle，理论上可安装，但本机同时缺 `/dev/kvm`，只能编译 APK，不能跑本地模拟器。

## 1. 环境事实

| 检查项 | 结果 |
|---|---|
| 操作系统 | Linux x86_64（内核 6.18.5） |
| Xcode / xcrun / swift / pod | 均未安装（`which` 无输出） |
| Java | 未安装（`java: command not found`） |
| Gradle / sdkmanager / adb | 均未安装 |
| `ANDROID_HOME` / `ANDROID_SDK_ROOT` | 均为空 |
| Android SDK 目录 | `/opt/android*`、`/usr/lib/android-sdk`、`~/Android/Sdk` 均不存在 |
| `/dev/kvm` | 不存在（无法使用 x86 模拟器） |
| 磁盘 | `/workspace` 剩余约 1.4 TB，空间充足 |

## 2. iOS：不可行，需要 macOS

iOS 应用只能用 Apple 的 Xcode 工具链构建，Xcode 只运行在 macOS。Linux 上的 Swift 工具链可以编译部分 Swift 代码，但无法链接 UIKit/SwiftUI、无法签名、无法打包 IPA。

要开始 iOS 客户端，最小条件：

1. 一台 macOS 14+ 机器（Mac mini 即可），或 GitHub Actions `macos-14` / `macos-15` runner，或团队自建 macOS CI。
2. Xcode 16+，命令行工具 `xcodebuild -version` 可用。
3. Apple Developer 账号（免费账号只能真机调试 7 天，TestFlight 需付费账号）。
4. 签名材料：开发证书、App ID、Provisioning Profile；CI 上使用 `fastlane match` 或手动导入 `.p12` + `.mobileprovision`。
5. 工程与依赖：SwiftUI + URLSession（或轻量网络层）+ SwiftData/Room 等价缓存；不引第三方 UI 库时无需 CocoaPods，SPM 足够。
6. 网络与安全：ATS 要求 HTTPS；自托管服务需要受信任证书，调试期可在 Info.plist 配置例外域。
7. 构建命令（在 macOS 上）：
   ```bash
   xcodebuild -project Ledger.xcodeproj -scheme Ledger \
     -destination 'generic/platform=iOS' -configuration Release \
     -archivePath build/Ledger.xcarchive archive
   xcodebuild -exportArchive -archivePath build/Ledger.xcarchive \
     -exportOptionsPlist ExportOptions.plist -exportPath build/ipa
   ```

## 3. Android：环境不具备，但可补齐

Android 构建不依赖操作系统（Linux 可用），当前缺的是工具链。补齐步骤：

1. 安装 JDK 17（Android Gradle Plugin 8.x 要求）。
2. 下载 Android command-line tools，设置：
   ```bash
   export ANDROID_HOME=$HOME/android-sdk
   export PATH=$PATH:$ANDROID_HOME/cmdline-tools/latest/bin:$ANDROID_HOME/platform-tools
   sdkmanager "platform-tools" "platforms;android-35" "build-tools;35.0.0"
   yes | sdkmanager --licenses
   ```
3. 安装 Gradle 8.7+（或用 Gradle Wrapper，仓库内自带即可）。
4. 配置镜像（若 `dl.google.com` / `repo.maven.apache.org` 受限）：在 `settings.gradle.kts` 使用阿里云 `google`、`mavenCentral` 镜像，仓库级 `gradle.properties` 设置代理。
5. 编译：
   ```bash
   ./gradlew :app:assembleDebug
   ./gradlew :app:bundleRelease   # AAB，上架用
   ```
6. 模拟器：当前无 `/dev/kvm`，x86 模拟器不可用；可选真机（adb over USB/网络）或云真机。仅编译 APK 不需要 KVM。
7. 预计磁盘占用：JDK + SDK + Gradle 缓存约 8–12 GB。

## 4. 两端共同的前置条件

- 服务端已具备 `/api/v1` 与 Bearer 令牌；原生端只需实现登录/令牌存储（Keychain / Keystore）、请求封装与错误映射。
- 周期、汇率、预算、预测必须继续由服务端计算，客户端只渲染，避免两端算法漂移。
- 需要一份稳定的 OpenAPI 3.1 文件作为客户端模型来源；当前契约以 `docs/api.md` 为准，尚未生成机器可读文件，这是开始原生端前的第一件事。
- 自托管部署需要可信 TLS 证书；否则 iOS ATS 与 Android Network Security Config 都要额外放行。

## 5. 建议

| 平台 | 当前可否构建 | 建议 |
|---|---|---|
| iOS | 否，平台限制 | P3 启动；租 macOS CI 或 Mac mini，先做 TestFlight 内测 |
| Android | 否，缺工具链 | 若要本地出包，按第 3 节安装；否则同样交给 CI |
| Web | 是 | 继续作为功能与验收基线 |

在原生端开工前，优先补两件事：生成 OpenAPI 3.1 契约文件、确定令牌刷新与多设备登录方案。否则两端会各自解释一遍错误码与字段。
