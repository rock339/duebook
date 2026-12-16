# /api/v1 契约骨架（P0）

本文档描述当前已实现的行为，与代码同步；示例中的金额单位均为最小货币单位（人民币为分，日元为元，科威特第纳尔为千分之一）。

## 1. 通用约定

| 主题 | 约定 |
|---|---|
| 基础路径 | `/api/v1` |
| 传输 | HTTP/1.1，JSON UTF-8；金额与日期不使用浮点 |
| 认证 | `Authorization: Bearer <session_token>`；`POST /auth/login` 或 `POST /auth/register` 返回会话令牌。`API_TOKEN` 仅作为可选的脚本/迁移引导令牌，默认关闭 |
| 金额 | 扁平字段：`amount_minor`（整数）+ `currency_code`（ISO 4217） |
| 日期 | 业务日期 `YYYY-MM-DD`；时间戳 RFC 3339 UTC |
| 标识 | UUIDv7 字符串，客户端可自带 `id` |
| 列表 | `{"data": [...], "meta": {"next_cursor": "", "has_more": false}}` |
| 分页 | `?limit=50&cursor=...`，未提供游标时从最新开始；`limit` 上限 200 |
| 版本 | 每个可编辑资源返回 `version` 与 `ETag: "<version>"` |
| 错误 | `application/problem+json`，含 `code`、`detail`、`request_id` |
| 追踪 | 响应头 `X-Request-Id` |
| 幂等 | 创建类接口以客户端 `id` 去重；`post`/`skip` 重复调用安全，`unpost` 仅对已入账期次生效 |
| If-Match | `PATCH`/`DELETE` 必须携带当前版本，缺失返回 `412`，过期返回 `409` |

### 1.1 错误结构

```json
{
  "type": "https://ledger.local/errors/validation_failed",
  "title": "Unprocessable Entity",
  "status": 422,
  "code": "validation_failed",
  "detail": "amount_minor: must_be_positive",
  "errors": [{ "field": "amount_minor", "code": "must_be_positive" }],
  "request_id": "req_9f3c1a"
}
```

| HTTP | code | 含义 |
|---|---|---|
| 400 | `invalid_json` | 请求体无法解析 |
| 401 | `unauthorized` | 缺少或错误的 Bearer token |
| 401 | `unauthorized` | 缺少、错误、过期或已吊销的会话令牌 |
| 401 | `invalid_credentials` | 邮箱/密码错误，或改密时当前密码错误 |
| 403 | `account_disabled` | 账户已停用 |
| 403 | `forbidden` | 已登录但角色不足（如普通用户访问管理接口） |
| 403 | `registration_disabled` | 管理员关闭了开放注册 |
| 404 | `not_found` | 资源不存在或已软删除 |
| 409 | `version_conflict` | If-Match 版本落后 |
| 409 | `setup_completed` | 已完成首次初始化，不能再次创建初始管理员 |
| 409 | `email_taken` | 注册/创建用户时邮箱已存在 |
| 409 | `cannot_modify_self` / `cannot_delete_self` | 管理员不能改自己的角色/状态或删除自己 |
| 409 | `last_admin` | 操作会导致没有可用管理员 |
| 429 | `login_locked` | 账号或来源 IP 登录失败次数超限，带 `Retry-After` |
| 429 | `rate_limited` | 通用请求频率超限 |
| 409 | `account_name_taken` / `tag_name_taken` | 名称唯一约束 |
| 409 | `account_in_use` | 账户有流水，需归档而非删除 |
| 409 | `category_in_use` / `category_has_children` | 分类被引用或仍有子分类 |
| 409 | `occurrence_skipped` / `occurrence_not_posted` | 状态不允许该操作 |
| 409 | `use_unpost` | 订阅生成的交易不能直接删除 |
| 409 | `price_version_overlap` | 同一生效日已有价格版本 |
| 409 | `budget_overlap` | 同范围同月份的预算已存在 |
| 412 | `precondition_failed` | 缺少或非法的 If-Match |
| 422 | `validation_failed` | 字段级校验失败（含 `weak_password`、`invalid_email`、`reset_token_used` 等） |
| 422 | `fx_rate_missing` / `fx_rate_stale` | 缺少 7 天内汇率 |
| 422 | `account_currency_mismatch` | 订阅币种与支付账户不一致 |
| 422 | `currency_mismatch` | 跨币种转账在当前阶段不支持 |

### 1.2 幂等

- `POST /transactions`、`POST /accounts`、`POST /categories`、`POST /subscriptions` 接受客户端 `id`。若同 ID 已存在，返回 `200` 与已有资源，不产生新行。
- `POST /occurrences/{id}/post`：首次返回 `created=true`，重复调用返回 `created=false` 与同一笔交易。数据库层由 `transactions(occurrence_id) WHERE status <> 'void'` 唯一索引兜底。
- `POST /occurrences/{id}/skip`：重复调用结果一致，不报错。
- `POST /occurrences/{id}/unpost`：只对 `posted` 期次生效，重复调用返回 `409 occurrence_not_posted`。

### 1.3 并发

- 更新与删除：`If-Match: "3"` 或 `If-Match: 3` 均可。
- 版本不匹配返回 `409`，客户端应重新拉取后由用户决定覆盖或放弃。
- 不做字段级自动合并，不做 last-write-wins。

## 2. 端点

### 2.1 基础

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/healthz` | 无需认证，返回 `{"status":"ok"}` |
| GET | `/ledger` | 账本设置 |
| PATCH | `/ledger` | 修改 `name`/`base_currency`/`timezone`，需 If-Match |
| GET | `/currencies` | 币种与小数位（exponent） |

### 2.2 账户、分类、标签

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/accounts?include_archived=1` | 含实时余额 |
| POST | `/accounts` | `name`、`type`、`currency_code`、`opening_balance_minor` |
| GET | `/accounts/{id}` | 单个账户 |
| PATCH | `/accounts/{id}` | 需 If-Match |
| DELETE | `/accounts/{id}` | 有流水时返回 409 |
| GET | `/categories?kind=expense` | 两级分类，`kind` 可过滤 |
| POST | `/categories` | `name`、`kind`、`parent_id`、`icon` |
| PATCH | `/categories/{id}` | 修改名称与图标，需 If-Match |
| DELETE | `/categories/{id}` | 有子类或流水时 409 |
| GET | `/tags` | 标签列表 |
| POST | `/tags` | `name`、`color` |
| DELETE | `/tags/{id}` | 软删除 |

### 2.3 交易

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/transactions` | 支持 `from,to,account_id,category_id,kind,status,q,cursor,limit,include_void` |
| POST | `/transactions` | 支出/收入；客户端可带 `id` |
| GET | `/transactions/{id}` | 详情 |
| PATCH | `/transactions/{id}` | 仅改分类、商家、备注、日期；金额不可改 |
| DELETE | `/transactions/{id}` | 软删除；订阅生成的交易返回 `409 use_unpost` |
| POST | `/transactions/{id}/void` | 作废（保留审计），转账会同时作废对端 |
| POST | `/transactions/{id}/restore` | 恢复为已入账 |
| POST | `/transfers` | 同币种转账，一次创建两条腿 |

交易由服务端决定币种（取账户币种）与本位币金额；请求不传 `currency_code`。

### 2.4 订阅

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/subscriptions?include_archived=1` | 含 `next_due_date`、`next_three` |
| POST | `/subscriptions` | 创建并生成未来 13 个月计划与初始价格版本 |
| GET | `/subscriptions/{id}` | 详情与未来 3 期 |
| PATCH | `/subscriptions/{id}` | 需 If-Match；改价会新增价格版本并重建未来计划 |
| DELETE | `/subscriptions/{id}` | 软删除并作废未来计划 |
| POST | `/subscriptions/{id}/cancel` | `effective_date`、`reason`；之后不再生成计划 |
| POST | `/subscriptions/{id}/pause` | `from`、`to`；区间内计划置 skipped |
| POST | `/subscriptions/{id}/resume` | 恢复暂停区间内的 skipped 计划 |
| POST | `/subscriptions/{id}/skip` | `due_date`；只跳过该期，锚点不变 |
| GET | `/subscriptions/{id}/price-versions` | 价格历史 |
| POST | `/subscriptions/{id}/price-versions` | 新增价格版本，`effective_from` 唯一 |
| GET | `/subscriptions/{id}/history` | `change_events` 时间线 |
| GET | `/subscriptions/{id}/occurrences` | 该订阅的期次，可带 `from`/`to` |
| POST | `/subscriptions/preview-schedule` | 不落库，返回未来 N 期日期 |

### 2.5 计划与日历

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/occurrences` | `from,to,status,source_type,source_id` |
| GET | `/calendar?month=2026-12` | 按日聚合金额与条数 |
| POST | `/occurrences/{id}/post` | 确认入账，可覆盖 `amount_minor`、`account_id`、`occurred_on` |
| POST | `/occurrences/{id}/skip` | 跳过该期 |
| POST | `/occurrences/{id}/unpost` | 作废关联交易并回到 planned |

### 2.6 预算与报表

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/budgets?month=2026-12` | 该月适用的预算 |
| POST | `/budgets` | `period`（month/year）、`scope`（total/category）、`amount_minor`、`start_month` |
| DELETE | `/budgets/{id}` | 需 If-Match |
| GET | `/budgets/usage?month=2026-12` | 执行进度 |
| GET | `/reports/summary?from=&to=&granularity=month` | 收入/支出/结余 |
| GET | `/reports/categories?from=&to=` | 分类占比 |
| GET | `/reports/subscriptions/forecast?months=12` | 未来 N 个月订阅现金流 |
| GET | `/reports/subscriptions/summary` | 订阅数、月均摊、年化 |

## 3. 示例

### 创建订阅

```http
POST /api/v1/subscriptions
Authorization: Bearer dev-token
Content-Type: application/json

{
  "name": "iCloud+ 200GB",
  "category_id": "cat_subscription",
  "account_id": "acc_cash",
  "currency_code": "CNY",
  "amount_minor": 2100,
  "cycle_unit": "month",
  "cycle_interval": 1,
  "anchor_date": "2026-01-31",
  "auto_renew": true
}
```

```json
{
  "id": "01a27555-eb6a-7a6c-9bb4-817de6261877",
  "status": "active",
  "next_due_date": "2026-12-31",
  "next_three": ["2026-12-31", "2027-01-31", "2027-02-28"],
  "version": 1
}
```

即使锚点是 1 月 31 日，2 月也只会落在 28 日，3 月回到 31 日，不会漂移。

### 确认扣费（幂等）

```http
POST /api/v1/occurrences/{id}/post
Content-Type: application/json

{ "amount_minor": 2100, "occurred_on": "2026-12-31" }
```

首次：

```json
{ "created": true, "occurrence": { "status": "posted" }, "transaction": { "id": "..." } }
```

重复调用：

```json
{ "created": false, "occurrence": { "status": "posted" }, "transaction": { "id": "..." } }
```

### 更新（If-Match）

```http
PATCH /api/v1/transactions/{id}
If-Match: "1"

{ "note": "改了备注" }
```

缺少 `If-Match` 返回 `412 precondition_failed`；版本落后返回 `409 version_conflict`。


## 3.5 提醒、汇率与备份（P1）

### 提醒

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/notifications?unread=1&limit=50` | 站内提醒，`meta.unread_count` 为未读数 |
| POST | `/notifications/{id}/read` | 标记单条已读，返回 204 |
| POST | `/notifications/read-all` | 全部已读，返回 `{"read": n}` |
| GET | `/reminder-rules` | 订阅的提醒规则 |
| PATCH | `/reminder-rules/{id}` | 改 `offsets_days`/`time_of_day`/`channels`/`enabled`，需 If-Match |
| POST | `/reminders/run` | 立即执行一轮展开与投递，返回 `expanded/sent/failed/skipped` |

默认规则：扣费 T−7/T−3/T−1，试用结束 T−3/T−1，时间 09:00（账本时区），渠道 `["inapp"]`。服务停机后多个档期同时到期时，只投递最接近到期日的一条，其余记为 `skipped`。

### 汇率

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/fx-rates/refresh` | 从 Frankfurter 拉取；失败返回 502，旧汇率保留 |
| GET | `/fx-rates/latest?base=CNY` | 各币种最新缓存汇率（1 外币 = x 本币） |
| PUT | `/fx-rates/{base}/{quote}/{date}` | 手动覆盖，`source=manual`，自动任务不再覆盖 |

```json
{
  "base": "CNY",
  "date": "2026-12-14",
  "count": 5,
  "fetched_at": "2026-12-14T16:33:05Z",
  "cached": false
}
```

### 缺汇率的外币交易

- `POST /transactions` 与 `POST /occurrences/{id}/post` 在缺少 7 天内汇率时**不再返回 422**，而是落单：`fx_pending=true`、`fx_rate=""`、`base_amount_minor=0`。
- 这类交易不计入 `/reports/summary`、`/reports/categories` 与预算执行，避免用 0 或猜测值污染统计。
- 补录：`POST /transactions/{id}/fx-rate`，body `{"rate":"7.2","fx_date":"2026-12-15"}`；返回补算后的交易，`fx_pending=false`。
- 查询待补：`GET /transactions?fx_pending=1`。

### 备份与恢复

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/backups/export` | body `{"passphrase":""}`；返回备份信封，可直接保存为 JSON |
| POST | `/backups/restore` | body `{"backup":{...},"passphrase":"","confirm":true}`；全量覆盖 |

明文信封：

```json
{
  "format": "ledger-backup",
  "version": 1,
  "created_at": "2026-12-15T00:00:00Z",
  "encrypted": false,
  "data": { "transactions": [ ... ] }
}
```

加密信封使用 `pbkdf2-hmac-sha256`（600,000 次）+ `aes-256-gcm`，`payload` 为 base64 密文；错误口令或篡改会解密失败。备份范围不含 `users`、`ledgers`、`sessions` 与导入批次历史，恢复只替换账本数据。恢复请求体上限 128MB（JSON），2 万笔数据约 15MB。


## 3.6 账单导入（P2）

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/imports/preview` | multipart：`file`、`format`、`account_id`、可选 `mapping`；返回批次、预览行、识别到的表头与映射 |
| GET | `/imports` | 最近批次 |
| GET | `/imports/{id}` | 批次详情与前 200 行 |
| POST | `/imports/{id}/commit` | body `{"default_category_id":""}`；确认写入，重复调用不重复导入 |

- 格式：`auto` / `alipay` / `wechat` / `generic`；自动识别按文件内容中的「支付宝」「微信支付」关键字。
- 编码：UTF-8（含 BOM）自动识别，否则按 GB18030 解码；支付宝/微信账单可直接导入。
- 映射：canonical 字段 `occurred_on/amount/direction/payee/note/external_id/status/category`；预览响应返回 `mapping`，再次预览时传 `mapping` JSON 可覆盖。
- 行状态：`ok`（可导入）、`duplicate`（重复）、`invalid`（日期/金额/状态异常）。
- 去重规则：① 交易单号已存在；② 同文件内单号或指纹重复；③ 指纹（日期 + 收支 + 金额 + 归一化商家）已存在。
- 确认导入在一个事务内写入 `transactions`，`created_by=import`，并写 `external_id`；缺汇率的行按 P1 规则落为 `fx_pending`。
- 同一批次重复 commit 返回相同计数；同一文件再次预览会全部标为 duplicate。

## 3.7 报表增强（P2）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/reports/trend?months=12` | 按月趋势，缺失月份补 0 |
| GET | `/reports/categories/compare?from=&to=` | 分类同比：本期 vs 去年同期，返回差额与变化率 |
| GET | `/reports/subscriptions/costs` | 每个订阅的年化成本（原币与本位币）及合计 |
| GET | `/reports/cashflow?months=12` | 前 6 个月实际 + 后续预测，一条序列内标注 `actual` / `forecast` |

现金流预测口径：预测支出 = 订阅 committed + 近 3 个月非订阅支出均值；预测收入 = 近 3 个月非订阅收入均值；当前月只保留实际点，预测从下月开始。响应中的 `assumption` 字段说明该口径，界面必须展示。


## 3.8 令牌管理与限流（P3）

### API 令牌

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api-tokens` | 令牌元数据（不含明文与哈希） |
| POST | `/api-tokens` | body `{"name":"ci"}`；返回一次性明文 `token` 与 `record` |
| DELETE | `/api-tokens/{id}` | 吊销，立即失效 |

- 只有引导令牌（环境变量 `API_TOKEN`）可以管理令牌；新建令牌为 `write` 权限，调用数据接口正常，但访问令牌管理返回 `403 forbidden`。
- 明文只在创建响应中出现一次；数据库仅存 SHA-256 哈希与前 10 位前缀。
- `last_used_at` 最多每 5 分钟刷新一次，避免每个请求都写库。

### 限流

- 默认每个令牌 120 请求/分钟，`RATE_LIMIT_PER_MIN=0` 关闭；健康检查不计入。
- 响应头：`RateLimit-Limit`、`RateLimit-Remaining`、`RateLimit-Reset`（Unix 秒）。
- 超限返回 `429 rate_limited`，带 `Retry-After`。
- 固定窗口、进程内计数；多实例部署时各自独立，单实例自托管够用。

### 导入行分类修改

`PATCH /imports/{id}/rows/{rowID}`，body `{"category_id":"cat_food"}`：

- 仅 `preview` 状态可改；
- 分类收支类型必须与行类型一致，否则 `422 kind_mismatch`；
- 传空字符串表示未分类；
- 已提交批次返回 `409 import_already_committed`。

## 3.9 首次初始化与账户生命周期

### 首次初始化

| 方法 | 路径 | 认证 | 说明 |
|---|---|---|---|
| GET | `/setup/status` | 公开 | `needs_setup`、`allow_registration`、`site_name`、`version` |
| POST | `/setup` | 公开，仅首次 | 创建第一个管理员；复用 `ledger_default`（保留旧版数据）并改写账本名/本位币/时区 |

```json
GET /api/v1/setup/status
{"needs_setup":true,"allow_registration":false,"site_name":"Duebook","version":"0.1.0"}
```

```http
POST /api/v1/setup
Content-Type: application/json

{"email":"admin@example.com","password":"password123","display_name":"Admin",
 "ledger_name":"家庭账本","base_currency":"CNY","timezone":"Asia/Shanghai"}
```

返回 `201`：

```json
{"token":"fs_sess_...","expires_at":"2027-01-14T08:00:00Z",
 "session_id":"01a...","user":{"id":"01a...","email":"admin@example.com",
 "role":"admin","status":"active","ledger_id":"ledger_default"}}
```

已完成初始化再次调用返回 `409 setup_completed`。密码至少 8 位。

### 登录、注册与找回

| 方法 | 路径 | 认证 | 说明 |
|---|---|---|---|
| POST | `/auth/login` | 公开 | 邮箱 + 密码，返回会话令牌与用户 |
| POST | `/auth/register` | 公开 | 仅当系统设置 `allow_registration=true`；为新用户创建独立账本 |
| POST | `/auth/forgot` | 公开 | 命中邮箱时生成一次性重置令牌，始终返回 `202` 通用文案 |
| POST | `/auth/reset` | 公开 | `token` + `new_password`；成功后吊销该用户全部会话 |
| GET | `/auth/me` | 会话 | 当前用户、会话 ID、是否 bootstrap |
| POST | `/auth/logout` | 会话 | 吊销当前会话，`204` |
| POST | `/auth/password` | 会话 | `current_password` + `new_password`；成功后吊销全部会话 |
| GET | `/auth/sessions` | 会话 | 当前用户未吊销会话，含 `current` 标记 |
| DELETE | `/auth/sessions/{id}` | 会话 | 吊销自己的指定会话，`204` |

```json
POST /api/v1/auth/login
{"email":"admin@example.com","password":"password123"}
```

登录失败按「账号 + 来源 IP」分别累计；默认 5 次失败锁定 15 分钟，可在系统设置调整（`login_max_failures`、`login_lockout_minutes`）。锁定期间即使密码正确也返回 `429 login_locked` 与 `Retry-After`；成功登录会清零计数。

```json
POST /api/v1/auth/forgot
{"email":"admin@example.com"}
```

始终返回 `202` 通用文案。命中账号时生成 30 分钟有效、只能使用一次的重置令牌，并通过可替换的 `mailer.Sender` 发送：
配置 `SMTP_HOST` 时走 SMTP；未配置时默认 `LogSender` 把邮件写入服务端日志。重置成功后该令牌标记已用，重放返回 `422 reset_token_used`，过期返回 `422 reset_token_expired`。
设置 `EXPOSE_RESET_TOKEN=1` 时响应额外返回 `reset_token`（仅单用户自托管/测试）。

### 权限边界

| 身份 | 业务数据 | 管理后台 | 账户安全 |
|---|---|---|---|
| 会话用户（`user`） | 仅自己的账本 | `403 forbidden` | 自己的会话/改密 |
| 会话用户（`admin`） | 自己的账本 | 全部管理接口 | 自己的会话/改密 |
| `API_TOKEN` 引导令牌 | `ledger_default` | 允许 | 不能改密；`/auth/me` 返回 bootstrap 资料 |
| API 令牌（`/api-tokens`） | 创建时所属账本 | `403` | 不能登录/改密 |

所有业务数据查询都按登录用户的 `ledger_id` 过滤；跨账本读取返回 `404`。注册用户会获得独立账本、默认 8 个支出分类、3 个收入分类与一个现金账户。

## 3.10 管理后台

除 `/auth/*` 外，以下接口要求 `role=admin`。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/admin/users?page=1&limit=20&q=` | 用户列表，分页 |
| POST | `/admin/users` | `email`、`password`、`display_name`、`role`；创建独立账本 |
| PATCH | `/admin/users/{id}` | 需 If-Match；改 `display_name`、`role`、`status`（active/disabled） |
| DELETE | `/admin/users/{id}` | 需 If-Match；软删除并吊销会话 |
| POST | `/admin/users/{id}/reset-password` | 生成临时密码，返回一次 `temporary_password` |
| GET | `/admin/settings` | 站点名、开放注册、会话有效期 |
| PATCH | `/admin/settings` | 字段同上，可部分提交 |
| GET | `/admin/audit?page=1&limit=20&action=&q=` | 审计日志，分页 |

分页响应统一为：

```json
{"data":[...],"meta":{"page":1,"limit":20,"total":3,"has_more":false}}
```

保护规则：

- 管理员不能修改自己的角色/状态（`409 cannot_modify_self`），也不能删除自己（`409 cannot_delete_self`）。
- 不能停用/降级/删除最后一个可用管理员（`409 last_admin`）。
- 停用或删除用户会立即吊销其全部会话（下一次请求 `401` 或 `403 account_disabled`）。
- 审计记录动作包括 `setup.completed`、`auth.login`、`auth.login_failed`、`auth.register`、`auth.logout`、`auth.password_changed`、`auth.password_reset_requested`、`auth.password_reset`、`auth.session_revoked`、`admin.user_created/updated/deleted`、`admin.password_reset`、`admin.settings_updated`。

系统设置：

```json
{"site_name":"Duebook","allow_registration":false,"session_ttl_days":30,
 "login_max_failures":5,"login_lockout_minutes":15,
 "updated_at":"2026-12-15T00:00:00Z","updated_by":"01a..."}
```

`session_ttl_days` 只影响新登录会话，范围 `1..365`；`login_max_failures` 范围 `1..100`，`login_lockout_minutes` 范围 `1..1440`。

## 3.11 旧的 API 令牌

`/api-tokens` 保留给脚本/CI：创建时绑定当前账本，只能访问该账本业务数据，不能进入管理后台，也不能用于登录 Web。新部署建议使用账号登录；`API_TOKEN` 环境变量仅作为迁移/运维引导令牌，默认关闭。

## 4. 本地运行

```bash
go build -o bin/server ./cmd/server
ADDR=:8080 DB_PATH=./data/ledger.db WEB_DIR=./web ./bin/server
# 浏览器打开 http://localhost:8080，首次进入会引导创建管理员
```

可选环境变量：

| 变量 | 默认 | 用途 |
|---|---|---|
| `API_TOKEN` | 空 | 可选的引导/脚本令牌；为空时只允许账号登录与首次初始化 |
| `EXPOSE_RESET_TOKEN` | `0` | 设为 `1` 时 `/auth/forgot` 在响应中返回重置令牌（仅单用户自托管） |
| `FX_BASE_URL` | `https://api.frankfurter.dev/v1` | 汇率上游，测试时可指向 mock |
| `FX_REFRESH_INTERVAL` | `6h` | 汇率刷新间隔 |
| `REMINDER_INTERVAL` | `30s` | 提醒扫描间隔 |
| `RATE_LIMIT_PER_MIN` | `120` | 每令牌每分钟请求上限，0 关闭 |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USER` / `SMTP_PASS` / `SMTP_FROM` | 空 / `587` | 邮件通道；`SMTP_HOST` 为空则只发站内 |
| `REMINDER_EMAIL_TO` | 空 | 邮件收件人；与 `SMTP_HOST` 同时存在才启用 |

首次启动自动建库、迁移并写入种子数据（默认账本、7 种币种、11 个分类、现金账户），随后由 `/setup` 创建管理员并接管默认账本。删除 `data/ledger.db` 可重置。

测试与静态检查：

```bash
go test ./...
golangci-lint run ./...
```
