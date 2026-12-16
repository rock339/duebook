# Duebook

自托管的记账 + 订阅管理服务：既要记清每天花了什么，也要管住 iCloud、Apple Music、QQ 会员这类周期性自动扣费。单二进制、单 SQLite 文件、数据不出本机。

当前版本：**0.1.1**（见 [VERSION](VERSION) 与 [CHANGELOG.md](CHANGELOG.md)）。

## 简介

大多数记账工具只记录"已经花掉的钱"，订阅管理工具只维护"下个月要扣多少"，两者各存一份数据，最终对不上账。Duebook 把两件事放进同一套账户、分类与币种体系：

- **记账**：账户、分类、标签、多币种、转账、预算与报表。
- **订阅**：周期规则、价格历史、试用期、扣费日历、提醒与未来 12 个月预测。
- **连接点**：订阅每一期扣费都能落成一笔真实交易，订阅的金额变化也留在同一条时间线上。

技术栈：Go 1.25 + SQLite（纯 Go 驱动，`CGO_ENABLED=0` 可静态编译）；Web 端 Vue 3 + 原生 JS + 手写 CSS，不引第三方 UI 组件库；HTTP API 由 Web 与未来的 iOS / Android 客户端共用。

## 导航

[简介](#简介) · [核心概念](#核心概念) · [特性](#特性) · [架构](#架构) · [目录](#目录) · [快速开始](#快速开始) · [三端客户端](#三端客户端) · [API 概览](#api-概览) · [部署](#部署) · [备份与恢复](#备份与恢复) · [版本](#版本) · [AI 协作开发](#ai-协作开发) · [文档](#文档)

## 核心概念

产品里只有两类东西：**意图**和**事实**。分清这两类，订阅与记账才不会互相污染。

| 概念 | 含义 | 主要载体 |
|---|---|---|
| 意图（intent） | "未来应该发生什么"，可以改、可以取消，不影响当前余额与报表 | `subscriptions`、`recurring_entries`、`occurrences` |
| 事实（fact） | "钱已经动了"，写一次就固化，参与余额、预算与所有报表 | `transactions` |
| occurrence（期次） | 一个意图在某个日期上的**一期**，是意图与事实之间的桥 | `occurrences` 表 |

**occurrence 的作用。** 创建订阅时，服务端按周期规则一次性展开未来 13 个月的期次，每期都是一条 `occurrences` 记录，状态为 `planned`。到了扣费日，用户确认（`POST /occurrences/{id}/post`）之后才生成对应的 `transactions`，状态变为 `posted`；跳过则 `skipped`，反悔用 `unpost` 作废交易并回到 `planned`。

这样设计带来三个性质：

1. **未来不影响现在。** 预测、日历、提醒都读意图，余额与报表只读事实。改订阅价格不会凭空改动历史报表。
2. **落账幂等。** `occurrences.status` 与 `transactions.occurrence_id` 上的部分唯一索引（`WHERE status <> 'void'`）双重保证：同一期重复 `post` 只会有一笔交易，第二次返回 `created=false` 与同一笔交易 ID。
3. **变更可追溯。** `price_versions` 与 `change_events` 只追加不修改；取消订阅只影响未来期次，历史扣费原样保留。

周期推算（月末 31 日、闰年 2 月 29 日、月末锚定）只有 `internal/cycle` 一个实现，客户端只调用 `POST /subscriptions/preview-schedule` 或读取已生成的期次，避免 Web 与原生端各算一遍导致日期漂移。

## 特性

### 账户、多用户与管理

- **首次初始化**：空库启动后浏览器进入向导创建第一个管理员；复用 `ledger_default` 并接管旧数据。
- **登录与会话**：邮箱 + 密码（PBKDF2-HMAC-SHA256，210,000 次）；会话令牌只存 SHA-256 哈希，带过期时间、IP、User-Agent；「我的」可查看并逐个吊销。登录失败按账号 + IP 累计，默认 5 次锁定 15 分钟，可配置。
- **密码生命周期**：自助改密（改后吊销其他会话、保留当前会话）、忘记密码一次性令牌（30 分钟、单次使用）、管理员生成临时密码；三种路径都会写审计。找回密码通过可替换的 Sender 发送，默认写服务端日志，配置 SMTP 后真实发信。
- **用户管理**：管理员可创建、停用、删除账户；停用/删除立即吊销会话；禁止改自己的角色/状态、禁止删除自己、禁止移除最后一个管理员。
- **每用户独立账本**：注册/创建用户时自动建账本、默认分类与现金账户；业务数据按登录用户 `ledger_id` 隔离，跨账本读取返回 404。
- **管理后台**：用户列表与分页、系统设置（站点名、开放注册、会话有效期）、审计日志筛选与分页，Web 页面遵循 `--ds-*` 规范。
- **审计**：登录成功/失败、注册、退出、改密、重置密码、会话吊销、管理员用户操作与设置变更，记录操作者、对象、IP、时间。

### 记账

- **账户与钱包**：现金、储蓄卡、信用卡等类型；实时余额、期初余额、归档；有流水的账户不允许删除，只能归档。
- **分类与标签**：两级收支分类（系统预置 11 个）+ 自由标签；分类被引用或有子类时拒绝删除。
- **多币种**：预置 7 种币种与小数位；汇率来自 Frankfurter（ECB 参考价），6 小时缓存，支持手动覆盖，手动值不会被自动任务覆盖。
- **缺汇率不阻塞记账**：外币交易缺 7 天内汇率时先落单（`fx_pending=true`、`base_amount_minor=0`），不计入报表，后续 `POST /transactions/{id}/fx-rate` 补录并回算。
- **转账**：同币种账户间转账一次生成两条腿（跨币种转账当前返回 `422 currency_mismatch`）。
- **周期性收支**：`recurring_entries` 与订阅分表，共用周期引擎。
- **预算**：月度/年度、总额/分类范围、执行进度（`rollover` 字段已存但未参与计算）。
- **报表**：收支汇总、分类占比、月度趋势（缺月补 0）、分类同比、现金流（前 6 个月实际 + 后续预测）、订阅年化成本。
- **导入导出与备份**：支付宝 / 微信 / 通用 CSV 导入，全量 JSON 备份与恢复。

### 订阅

- **周期**：月 / 季 / 年 / 自定义（`cycle_unit` + `cycle_interval`），支持月末锚定，31 日订阅在 2 月自动落到 28/29 日且不漂移。
- **字段**：名称、供应商、分类、支付账户、币种、金额、首次扣费日、免费试用结束日、是否自动续费。
- **扣费日历**：按日聚合金额与条数（`GET /calendar?month=`）。
- **计划**：创建时生成未来 13 个月期次；图片式预览接口不落库。
- **提醒**：默认扣费 T−7 / T−3 / T−1、试用结束 T−3 / T−1，每天 09:00（账本时区），渠道为站内；配置 SMTP 后可同时发邮件。服务停机导致多个档期同时到期时，只投递最接近到期日的一条，其余记为 skipped。
- **预测**：未来 12 个月订阅现金流，以及每个订阅的年化成本（原币 + 本位币）。
- **变更历史**：涨价（新增价格版本并重建未来计划）、取消（生效日 + 原因）、暂停/恢复、跳过单期、价格版本与 `change_events` 时间线。

### 安全与运维

- 日常使用 Bearer 会话令牌；`API_TOKEN` 是可选的引导/脚本令牌，默认关闭。`/api-tokens` 仍可为脚本创建只具备写权限的长期令牌，数据库只存 SHA-256 哈希与前缀，明文只在创建时出现一次。
- 每令牌/每 IP 限流（默认 120 次/分钟，进程内固定窗口），超限返回 `429 rate_limited` 与 `Retry-After`。
- 备份支持口令加密（PBKDF2-HMAC-SHA256 600,000 次 + AES-256-GCM），恢复为事务内全量覆盖。
- 提供 Dockerfile / Compose 与 systemd unit + 备份 timer；`scripts/restore-drill.sh` 在临时库上做恢复演练，不触碰生产数据。
- 登录失败锁定（账号 + IP）与会话过期均在服务端判定；管理后台可调失败上限与锁定时长。
- 自托管默认用日志 Sender 输出找回邮件；配置 `SMTP_HOST` 后密码找回与提醒邮件共用 SMTP。令牌 30 分钟过期且只能使用一次。

## 架构

```
                 ┌──────────────────────────────┐
  Vue3 Web ──────┤  web/ (index.html/app.js/css)│
  (vendored)     │  无构建步骤、无 UI 库          │
                 └──────────────┬───────────────┘
                                │ 静态文件
┌────────────┐   HTTP/JSON   ┌──▼───────────────────────────┐
│ iOS/Android│──────────────►│ cmd/server (net/http)        │
│ (计划中)    │  Bearer token │  ADDR / DB_PATH / WEB_DIR    │
└────────────┘               └──┬───────────────────────────┘
                                │
                     ┌──────────▼───────────┐
                     │ internal/api         │ 路由、认证、限流、problem+json
                     └──────────┬───────────┘
                                │
                     ┌──────────▼───────────┐
                     │ internal/store       │ 事务、SQL、迁移、幂等
                     └──────────┬───────────┘
                                │
                     ┌──────────▼───────────┐
                     │ SQLite (单文件)       │ MaxOpenConns(1)
                     └──────────────────────┘

  纯计算包（无 IO，可单测）：
  internal/cycle   周期与月末锚定
  internal/money   最小货币单位整数运算
  internal/fx      汇率方向与换算
  internal/importer 账单解析、编码、去重指纹
  internal/backup  备份信封与加解密
  internal/scheduler 提醒展开与投递
```

关键约束：

- **金额用整数最小单位**（人民币为分），`base_amount_minor` 在写入时固化，历史报表不随新汇率变化。
- **服务端算，客户端渲染**：周期、汇率、预算、预测都在服务端完成，客户端只展示结果。
- **乐观并发**：可编辑资源返回 `version` 与 `ETag`，`PATCH`/`DELETE` 必须带 `If-Match`，缺失 `412`、过期 `409`，不做 last-write-wins。
- **SQLite 单写连接**：正确性优先，单用户自托管够用，代价是并发吞吐受限。
- **迁移随启动执行**：`internal/store/migrations/0001_p0.sql` … `0009_reminder_recipient.sql`，含账户、会话、审计、系统设置、分类键与余额汇总。

## 目录

```
.
├── cmd/server/            # 入口：读环境变量、启动 HTTP、迁移、调度器
├── internal/
│   ├── api/               # 路由与 handler、认证、限流、problem+json
│   ├── store/             # 数据访问、事务、迁移、幂等落账
│   │   └── migrations/    # 0001_p0 … 0009_reminder_recipient
│   ├── auth/              # 密码哈希、会话/重置令牌
│   ├── cycle/             # 周期推算（月末、闰年、锚定）
│   ├── money/             # 货币最小单位运算
│   ├── fx/                # 汇率拉取、缓存、换算
│   ├── importer/          # 支付宝/微信/通用 CSV 解析与去重
│   ├── backup/            # 备份信封、PBKDF2 + AES-256-GCM
│   ├── scheduler/         # 提醒展开与投递
│   ├── mailer/            # SMTP 通道（可选）
│   ├── ratelimit/         # 每令牌固定窗口限流
│   └── domain/            # 共享数据结构与错误码
├── web/                   # Vue 3（vendored）+ app.js + styles.css
│   ├── vendor/            # vue.global.prod.js，本地托管
│   └── tests/             # Vitest + Testing Library 交互测试
├── clients/
│   ├── android/           # Kotlin + Jetpack Compose，Gradle 工程与测试
│   ├── ios/               # SwiftUI + URLSession + Keychain，Xcode 工程与 XCTest
│   └── README.md          # 三端职责、构建步骤与测试矩阵
├── package.json           # Web 测试依赖（Vitest/jsdom/Testing Library）
├── vitest.config.mjs
├── deploy/                # systemd unit、备份 service/timer
├── scripts/               # start.sh、backup.sh、restore-drill.sh、smoke.py
├── docs/                  # API 契约、决策记录、部署手册、原生端评估
├── Dockerfile             # 多阶段构建，运行用户 uid 10001
├── docker-compose.yml
├── .env.example           # 环境变量模板（不含真实密钥）
├── .golangci.yml          # golangci-lint v2 配置
├── Makefile
├── CHANGELOG.md
└── VERSION
```

## 快速开始

前置：Go 1.25+（`go.mod` 声明 `go 1.25.0`）。运行服务不需要 Node.js、不需要 CGO、不需要数据库服务；执行 Web 测试需要 Node 20+。

### 从零到可用

1. 启动（自动编译单二进制、建目录、跑迁移）：

   ```bash
   git clone https://github.com/rock339/duebook.git
   cd duebook
   ./scripts/start.sh
   ```

   也可以手动：`make build && make run`。

2. 浏览器打开 <http://localhost:8080>。首次进入会出现初始化向导，填写管理员邮箱、密码、账本名称与本位币。创建成功后直接进入账本，原 `ledger_default` 数据会被接管，不会丢。

3. 进入「管理」→「系统设置」：按需开启「允许访客自行注册」、调整会话有效期与站点名称。

4. 「管理」→「用户」可创建/停用/删除用户、重置临时密码；每个用户拥有独立账本，互不可见。

5. 「我的」可改密码、查看并吊销登录会话；「管理」→「审计」查看登录与管理操作记录。

6. 到「账户」页配置汇率与备份；建议用 `scripts/backup.sh` 做定时加密备份。

自定义启动：

```bash
ADDR=:8080 \
DB_PATH=./data/ledger.db \
WEB_DIR=./web \
./bin/server
```

`API_TOKEN` 默认空，只用于脚本/迁移；日常登录走账号会话。删除 `data/ledger.db` 可重置整个实例。

| 变量 | 默认 | 用途 |
|---|---|---|
| `ADDR` | `:8080` | 监听地址 |
| `DB_PATH` | `./data/ledger.db` | SQLite 文件路径，目录自动创建 |
| `API_TOKEN` | 空 | 可选引导/脚本令牌；为空时只能账号登录与首次初始化 |
| `EXPOSE_RESET_TOKEN` | `0` | 设为 `1` 时找回密码接口直接返回重置令牌，仅单用户自托管使用 |
| `WEB_DIR` | `./web` | Web 静态文件目录 |
| `FX_BASE_URL` | `https://api.frankfurter.dev/v1` | 汇率上游，可指向 mock |
| `FX_REFRESH_INTERVAL` | `6h` | 汇率刷新间隔 |
| `REMINDER_INTERVAL` | `30s` | 提醒扫描间隔 |
| `RATE_LIMIT_PER_MIN` | `120` | 每令牌/每 IP 每分钟请求上限，`0` 关闭 |
| `TRUSTED_PROXIES` | 空 | 逗号分隔的可信反向代理 IP/CIDR；仅来自这些代理时信任 `X-Forwarded-For` |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USER` / `SMTP_PASS` / `SMTP_FROM` | 空 / `587` | 邮件通道；用于密码找回与提醒，`SMTP_HOST` 为空时找回邮件写日志 |
| `REMINDER_EMAIL_TO` | 空 | 邮件收件人；与 `SMTP_HOST` 同时存在才启用 |

验证与检查：

```bash
go test ./...              # 或 make test
golangci-lint run ./...    # 或 make lint，需自行安装 golangci-lint v2

npm install && npm run test:web                 # Web：Vitest + Testing Library
cd clients/android && ./gradlew :app:testDebugUnitTest   # Android：JVM + Compose(Robolectric)
```

端到端冒烟（可选）：`python3 scripts/smoke.py http://localhost:8080/api/v1 <session-or-api-token>`。

## 三端客户端

Web 是功能与验收基线；Android 与 iOS 共用同一套 `/api/v1` 契约与 Bearer 令牌，周期、汇率、报表与订阅预测仍由服务端计算，客户端只渲染。详细目录、构建命令与测试矩阵见 [clients/README.md](clients/README.md)。

| 端 | 技术栈 | 覆盖 | 本环境状态 |
|---|---|---|---|
| Web | Vue 3（vendored）+ 原生 JS/CSS，无 UI 库 | 全部 P0–P3 页面 | 运行基线；新增 5 个 Vitest 交互测试，全部通过 |
| Android | Kotlin 2.0 + Jetpack Compose + HttpURLConnection | 登录、流水、记一笔、订阅、月度报表 | `assembleDebug` 成功；JVM/Compose 测试见实测表 |
| iOS | SwiftUI + URLSession + Keychain | 登录、流水、记一笔、订阅、月度报表 | Xcode 工程与 XCTest 写全；Linux 无 Xcode，**未编译、未执行** |

客户端约束：

- 登录即 `GET /ledger` 校验令牌；Android 令牌存 `EncryptedSharedPreferences`，iOS 存 Keychain。
- 交易只提交 `amount_minor` 整数，币种与小数位取自 `/currencies`；更新/删除必须带 `If-Match`。
- 不在客户端重算订阅周期、汇率或预算，避免与服务端漂移。
- Android Debug 允许局域网明文 HTTP，Release 需 HTTPS；iOS 的 ATS 例外仅用于自托管调试，发布前应删除。
- 原生端把 Web 的 `--ds-*` 映射为各自设计 token，不使用玻璃拟态、装饰性渐变或 3D 效果。


## API 概览

基础路径 `/api/v1`，JSON UTF-8，金额为整数最小单位 + `currency_code`，日期 `YYYY-MM-DD`，ID 为 UUIDv7 字符串，列表统一 `{"data": [...], "meta": {...}}` 并支持 `?limit&cursor`。错误为 `application/problem+json`，带 `code`、`detail`、`request_id`。完整契约见 [docs/api.md](docs/api.md)。

| 分组 | 代表端点 |
|---|---|
| 基础 | `GET /healthz`、`GET /ledger`、`PATCH /ledger`、`GET /currencies` |
| 账户 / 分类 / 标签 | `GET /accounts`、`POST /accounts`、`PATCH /accounts/{id}`、`DELETE /accounts/{id}`、`GET /categories`、`POST /categories`、`GET /tags`、`POST /tags` |
| 交易 | `GET /transactions`、`POST /transactions`、`PATCH /transactions/{id}`、`DELETE /transactions/{id}`、`POST /transactions/{id}/void`、`POST /transactions/{id}/restore`、`POST /transactions/{id}/fx-rate`、`POST /transfers` |
| 订阅 | `GET /subscriptions`、`POST /subscriptions`、`PATCH /subscriptions/{id}`、`DELETE /subscriptions/{id}`、`POST /subscriptions/{id}/cancel`、`POST /subscriptions/{id}/pause`、`POST /subscriptions/{id}/skip`、`GET /subscriptions/{id}/price-versions`、`GET /subscriptions/{id}/history`、`POST /subscriptions/preview-schedule` |
| 期次与日历 | `GET /occurrences`、`GET /calendar?month=`、`POST /occurrences/{id}/post`、`POST /occurrences/{id}/skip`、`POST /occurrences/{id}/unpost` |
| 预算与报表 | `GET /budgets`、`POST /budgets`、`GET /budgets/usage`、`GET /reports/summary`、`GET /reports/categories`、`GET /reports/trend`、`GET /reports/cashflow`、`GET /reports/categories/compare`、`GET /reports/subscriptions/forecast`、`GET /reports/subscriptions/costs` |
| 提醒 | `GET /notifications`、`POST /notifications/{id}/read`、`GET /reminder-rules`、`PATCH /reminder-rules/{id}`、`POST /reminders/run` |
| 汇率 | `POST /fx-rates/refresh`、`GET /fx-rates/latest`、`PUT /fx-rates/{base}/{quote}/{date}` |
| 备份 | `POST /backups/export`、`POST /backups/restore` |
| 导入 | `POST /imports/preview`、`GET /imports`、`GET /imports/{id}`、`POST /imports/{id}/commit`、`PATCH /imports/{id}/rows/{rowID}` |
| 令牌 | `GET /api-tokens`、`POST /api-tokens`、`DELETE /api-tokens/{id}` |

两条最容易踩的约定：

```http
PATCH /api/v1/transactions/{id}
Authorization: Bearer <token>
If-Match: "1"

{ "note": "改了备注" }
```

缺少 `If-Match` 返回 `412 precondition_failed`，版本落后返回 `409 version_conflict`。

```http
POST /api/v1/occurrences/{id}/post
Content-Type: application/json

{ "amount_minor": 2100, "occurred_on": "2026-12-31" }
```

首次返回 `created=true`，重复调用返回 `created=false` 与同一笔交易 ID。

## 导入（支付宝 / 微信 / CSV）

Web 端「报表 → 导入」或直接调用 API。流程是**先预览、后确认**，预览阶段不写交易。

```bash
curl -fsS -X POST http://127.0.0.1:8080/api/v1/imports/preview \
  -H "Authorization: Bearer $TOKEN" \
  -F file=@alipay_record_20261215.csv \
  -F format=auto \
  -F account_id=$ACCOUNT_ID
```

- **格式**：`auto`（默认）/ `alipay` / `wechat` / `generic`。`auto` 依据文件内容中的「支付宝」「微信支付」关键字识别。
- **编码**：UTF-8（含 BOM）直接读，否则按 GB18030 解码；支付宝、微信历史导出可以直接拖进来。
- **字段映射**：canonical 字段为 `occurred_on / amount / direction / payee / note / external_id / status / category`；预览响应返回识别到的 `mapping`，可修改后带上 `mapping` JSON 重新预览，Web 端每行都有分类下拉框（`PATCH /imports/{id}/rows/{rowID}`，仅预览状态可改）。
- **行状态**：`ok` 可导入、`duplicate` 重复、`invalid` 日期或金额异常。
- **去重规则**：① 交易单号已存在；② 同一文件内单号或指纹重复；③ 指纹（日期 + 收支 + 金额 + 归一化商家）已命中。宁可漏判、不重复记账。
- **确认写入**：`POST /imports/{id}/commit`，单事务写入 `transactions`，`created_by=import` 并写 `external_id`；同一批次重复 commit 返回相同计数，不会翻倍。缺汇率的行按 `fx_pending` 规则落单。

实测（2,000 行支付宝账单）：预览 210ms、提交 277ms、写入 2,000 笔，0 重复 0 无效。

## 部署

### Docker Compose

```bash
cp .env.example .env      # 可选；所有值都有默认
docker compose up -d --build
curl -fsS http://127.0.0.1:8080/api/v1/healthz
# 打开 http://localhost:8080 完成管理员初始化
```

- 不需要预填 `API_TOKEN`；首次访问走浏览器向导。需要脚本令牌时再在 `.env` 设置。
- 数据在命名卷 `ledger-data` 的 `/data/ledger.db`；容器以 uid 10001 非 root 运行，内置 `HEALTHCHECK`。
- 升级：`docker compose build && docker compose up -d`，迁移在启动时自动执行。
- 对外请放在 Caddy / Nginx 之后由反向代理处理 HTTPS，原生端与 Web 共用同一地址。
- 备份/恢复、汇率刷新、提醒手动执行属于全局操作，仅管理员可用。

### 二进制 + systemd

```bash
go build -trimpath -o bin/server ./cmd/server
sudo useradd --system --home /var/lib/duebook --shell /usr/sbin/nologin duebook
sudo install -m 0755 bin/server /usr/local/bin/duebook
sudo install -m 0755 scripts/backup.sh /usr/local/bin/duebook-backup
sudo install -d /usr/share/duebook && sudo cp -r web/* /usr/share/duebook/
sudo install -d -o duebook -g duebook /var/lib/duebook /var/backups/duebook
sudo install -d /etc/duebook && sudo install -m 0600 .env /etc/duebook/env
sudo cp deploy/duebook.service deploy/duebook-backup.service \
        deploy/duebook-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now duebook.service duebook-backup.timer
```

- unit 只监听 `127.0.0.1:8080`，`ProtectSystem=strict` + `ReadWritePaths=/var/lib/duebook`，运行用户无 shell。
- 备份 timer 每天 03:30 触发，`Persistent=true` 会补跑错过的任务。

> 这两个部署路径**尚未在真实容器/主机上跑通**：当前开发环境没有 docker，也没有 systemd init，只完成了 `CGO_ENABLED=0` 静态构建（16 MB）与 `systemd-analyze verify` 语法校验。首次部署请自行验证健康检查与重启行为。详见 [docs/release-notes/v0.1.0.md](docs/release-notes/v0.1.0.md)。

## 备份与恢复

两条路：API 直连与脚本封装。备份是 JSON 信封，默认含全部账本的业务数据，不含 `users` / `ledgers` / `sessions`，恢复不会破坏实例身份与登录态。备份/恢复是全局操作，仅管理员可用。

```bash
# 加密备份（口令至少 8 位）
API_BASE=http://127.0.0.1:8080/api/v1 \
API_TOKEN="$TOKEN" \
BACKUP_DIR=/var/backups/duebook \
BACKUP_PASSPHRASE='至少八位的口令' \
./scripts/backup.sh

# 恢复演练：临时端口 + 临时数据库，不动生产
BACKUP_DIR=/var/backups/duebook \
BACKUP_PASSPHRASE='至少八位的口令' \
./scripts/restore-drill.sh
```

- 加密：`pbkdf2-hmac-sha256`（600,000 次）+ `aes-256-gcm`，AAD 绑定信封头部，错误口令或篡改直接解密失败。
- 恢复为**全量覆盖**，请求需 `confirm=true`，整个恢复在一个事务里，失败整体回滚；请求体上限 128MB（2 万笔约 15MB）。
- 脚本默认保留 14 天（`KEEP_DAYS` 可调），同时写 `.sha256` 校验文件。
- 还原单条记录：`POST /backups/restore` 直接提交信封 JSON；纯只读检查也可以只解信封里的 `data`。
- **口令丢失无法恢复**，不要把口令和备份放在同一目录。

实测：37,190 字节加密备份、恢复演练写入 70 行（accounts=3、transactions=6）且生产库未变；2 万笔加密导出 524ms / 15.2MB，恢复 9.3s。

## 版本

当前 `0.1.1`。版本号只在 [VERSION](VERSION) 维护，构建时经 `-ldflags -X duebook/internal/api.version` 注入（`Makefile` 与 `Dockerfile` 已接线）；HTTP API 契约见 `docs/api.md`，变更记录见 [CHANGELOG.md](CHANGELOG.md)。

0.1.1 是 0.1.0 之上的健壮性/安全/性能收紧，未改变对外功能范围，见 [0.1.1 release notes](docs/release-notes/v0.1.1.md)。

0.1.0 的含义是**功能闭环、单机自托管可用**，不是生产就绪：Docker/systemd 实机部署、真实 SMTP 投递、10 万笔以上数据量仍未验证；Android 已编译并通过 JVM/Compose 测试，但未在真机/模拟器运行；iOS 工程与源码已写全，受 Linux 环境限制未编译。清单见 [release notes](docs/release-notes/v0.1.0.md)。

## 许可证

[GNU General Public License v3.0](LICENSE)（仓库根目录 `LICENSE`）。

## AI 协作开发

本项目由 AI Agent 在人工给定的产品方案与技术约束下实现，人工负责目标定义、方案取舍与验收。为便于后续维护，把实际情况写清楚：

**AI 完成的部分**

- 服务端全部代码：`cmd/server`、`internal/*`（api、store、cycle、money、fx、importer、backup、scheduler、mailer、ratelimit、domain）以及 9 个迁移文件。
- Web 端全部代码：`web/index.html`、`app.js`、`styles.css`，Vue 3 以 vendored 文件本地托管，无构建步骤、无第三方 UI 库。
- 三端客户端：Web 交互测试（Vitest）、`clients/android`（Kotlin + Compose + Gradle）、`clients/ios`（SwiftUI + Xcode 工程 + XCTest）。
- 后端测试：`internal/api` 的 httptest 用例与 `cmd/server` 的环境变量单测。
- 部署与运维物：`Dockerfile`、`docker-compose.yml`、`deploy/*.service|timer`、`scripts/backup.sh`、`restore-drill.sh`、`smoke.py`、`Makefile`。
- 文档：`docs/api.md`、`docs/decisions.md`、`docs/native-build-eval.md`、`docs/delivery.md`、`clients/README.md`、本 README、CHANGELOG 与 release notes。

**实测状态（2026-12-15，在本仓库工作目录重新执行）**

| 项目 | 命令 | 结果 |
|---|---|---|
| 单元测试 | `go test ./...` | 所有含测试的包通过；`internal/api` 26 个测试 + 23 个子测试、`cmd/server` 3 个、`internal/auth` 5 个 |
| 静态检查 | `golangci-lint run ./...` | 0 issues；使用仓库内 `.golangci.yml`（`default: standard` + bodyclose/errorlint/misspell/nilerr/unconvert），无 `//nolint` 豁免 |
| 覆盖率 | `go test ./... -cover` | money 94.4%、cycle 83.1%、ratelimit 81.8%、importer 81.2%、fx 80.5%、backup 73.1%、scheduler 50.5%、store 45.4%、mailer 42.3%；api 48.1%、auth 82.7%、cmd/server 25.0% |
| Web 测试 | `npm run test:web` | 9/9 通过（初始化、登录、会话吊销、管理设置/建用户、记账、订阅、导入、报表） |
| Android 构建 | `./gradlew :app:assembleDebug` | 成功，`app-debug.apk` 约 11 MB |
| Android 测试 | `./gradlew :app:testDebugUnitTest` | 20/20 通过（请求层 6、仓库 5、金额 3、Compose UI 6） |
| iOS 语法自检 | `swiftc -parse` | 15/15 Swift 文件通过；21 个 XCTest 方法未编译/未执行 |
| 静态构建 | `CGO_ENABLED=0 go build` | 成功，产物 16 MB，与 Dockerfile 构建路径一致 |

**已知薄弱点（不夸大）**

- `internal/api` 覆盖账户/交易/订阅、幂等、If-Match、跨账本隔离、首次初始化、登录/注册/改密/找回、会话、管理员守卫、登录锁定、分页与审计；限流、导入、备份的极端分支仍主要依赖 store 层测试与冒烟脚本。
- `internal/store` 覆盖率 45.4%，未覆盖的多为 CRUD 校验分支与冲突路径。
- Web 端 9 个交互测试覆盖认证、管理后台与主要记账流程；提醒、备份恢复、账户管理与深色主题尚未纳入自动化。
- Android 只在 JVM/Robolectric 上验证，未在真机/模拟器执行 instrumented 测试；客户端仍是令牌登录，邮箱密码登录/账户页在 Web 与 iOS。
- iOS 未经 Xcode 编译与 XCTest 执行，SwiftUI 布局、Keychain 与 ATS 行为需在 macOS 上验证。
- 登录锁定与审计表使用 SQLite 持久化；限流仍是进程内固定窗口，多实例部署各自独立。
- 备份/恢复与汇率刷新是全局管理员操作；备份包含所有账本的业务数据，恢复会全量覆盖。
- 性能数据来自本机单连接 SQLite 与环回网络（2 万笔报表 p50 约 38–40ms、2,000 行导入 277ms），不代表公网或多用户并发表现。

**需要人工复核的点**

1. **领域正确性**：月末锚定、闰年、试用转付费、涨价的生效边界这些规则是否符合你的真实账单习惯，值得逐条对照。
2. **数据安全**：备份加密参数（PBKDF2 600k 迭代）、口令管理流程、磁盘加密假设，建议按自己的威胁模型再过一遍。
3. **部署物**：Dockerfile 与 systemd unit 只在语法层面校验过，请在目标机器上实际启动、重启、断电恢复各验证一次。
4. **认证模型**：当前是单用户固定令牌 + 引导令牌管理，适合个人自托管；若要多人或公网暴露，需要替换为登录会话与刷新令牌。
5. **界面细节**：信息层级、移动端密度、深色主题对比度属于主观判断，建议以真实数据实际操作一轮再定。
6. **许可证与合规**：GPL-3.0 是否是你想要的分发方式，以及第三方依赖（`modernc.org/sqlite`、`golang.org/x/text`、Vue 3）的许可证兼容性，需要人工确认。

## 文档

| 文件 | 内容 |
|---|---|
| [docs/README.md](docs/README.md) | 文档索引与阅读顺序 |
| [clients/README.md](clients/README.md) | Web / Android / iOS 三端说明、构建命令与测试矩阵 |
| [docs/api.md](docs/api.md) | `/api/v1` 完整契约、错误码、端到端示例 |
| [docs/decisions.md](docs/decisions.md) | 关键决策记录与各阶段实测数据 |
| [docs/delivery.md](docs/delivery.md) | 交付清单、部署手册、备份运维 |
| [docs/native-build-eval.md](docs/native-build-eval.md) | iOS / Android 构建链评估与前置条件 |
| [docs/release-notes/v0.1.1.md](docs/release-notes/v0.1.1.md) | 0.1.1 范围与未验证项 |
| [docs/release-notes/v0.1.0.md](docs/release-notes/v0.1.0.md) | 0.1.0 范围与未验证项 |
