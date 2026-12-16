# 更新日志

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [0.1.1] - 2026-12-15

在 0.1.0 功能闭环的基础上做的一轮健壮性、安全性与性能收紧。

### 修复

- **登录与找回密码时序**：对未知邮箱执行同样的口令哈希/重置令牌生成流程，避免通过响应时间枚举已注册邮箱。
- **改密会话策略**：改密后保留当前会话、仅吊销其他会话，不再强制把当前设备一并登出。
- **转账幂等**：`POST /transfers` 支持客户端 `id` 作为幂等键，重复提交返回既有两条腿，不重复入账。
- **反向代理识别**：新增 `TRUSTED_PROXIES`，仅在白名单代理转发时信任 `X-Forwarded-For`，其余按直连地址取客户端 IP。
- **金额边界**：`monthlyAmount` 改用大整数中间值防溢出；`FormatMinor` 正确处理 `math.MinInt64`；周期/预算换算全程整数。
- **UTF-8 安全截断**：User-Agent 等客户端输入按完整字符截断，不再切出半个多字节字符。
- **提醒与清理**：提醒作业加 TTL 与旧作业撤销；调度器顺带清理过期/已用的密码重置令牌。

### 性能

- **导入去重**：移除逐行 `externalIDExists` 预检查，依赖唯一索引 + `ON CONFLICT DO NOTHING` 完成去重。
- **报表汇率**：分类/现金流报表与订阅成本报表合并重复汇率查询，按货币缓存 exponent 与汇率。
- **周期展开**：订阅期次投影复用账本币种与 exponents，不再为每一期重复查询元数据。
- **SMTP**：邮件发送加入超时控制，避免慢上游长时间占用请求。

### 工程

- 模块名由 `finance-suite` 重命名为 `duebook`（`go.mod` 与全部内部 import）。
- 版本号统一由 `VERSION` 经 `-ldflags -X duebook/internal/api.version` 注入，Makefile 与 Dockerfile 均已接入。
- 部署产物（Docker 镜像、systemd unit、运行用户/目录、备份脚本）中的 `finance-suite` 命名统一改为 `duebook`。

## [0.1.0] - 2026-12-15

首个可自托管运行的完整版本：记账与订阅管理共用账户、分类与币种体系，订阅扣费可落成真实账目。

### 新增

- **账户与钱包**：现金/储蓄卡/信用卡等类型，实时余额、期初余额、归档；有流水的账户只能归档不能删除。
- **分类与标签**：两级收支分类（系统预置 11 个）与自由标签，删除时校验引用关系。
- **多币种**：预置 7 种币种与小数位；Frankfurter（ECB 参考价）汇率自动刷新、6 小时缓存、手动覆盖优先；缺汇率交易先落单（`fx_pending`）后补录回算。
- **交易**：支出/收入、同币种转账（两条腿）、作废与恢复、软删除；金额最小单位整数存储，`base_amount_minor` 写入时固化。
- **周期性收支**：`recurring_entries` 与订阅分表，共用周期引擎。
- **预算**：月度/年度、总额/分类范围、执行进度查询。
- **报表**：收支汇总、分类占比、月度趋势（缺月补 0）、分类同比、现金流（实际 + 预测）、订阅年化成本。
- **订阅管理**：月/季/年/自定义周期、月末锚定、首次扣费日、免费试用、自动续费、价格版本历史、取消/暂停/恢复/跳过单期；创建时展开未来 13 个月期次。
- **期次（occurrence）与扣费日历**：`planned` / `posted` / `skipped` / `void` 状态机，`post` 幂等落账，`unpost` 回退。
- **提醒**：扣费 T−7/T−3/T−1、试用 T−3/T−1，默认 09:00（账本时区）站内提醒；支持 SMTP 邮件通道；停机补发时多档期折叠为一条。
- **账单导入**：支付宝 / 微信支付 / 通用 CSV，UTF-8 与 GB18030 自动识别，表头映射可见可改，预览阶段逐行改分类，单号 + 指纹三重去重，确认后单事务写入。
- **备份与恢复**：JSON 信封，可选口令加密（PBKDF2-HMAC-SHA256 600,000 次 + AES-256-GCM），恢复为事务内全量覆盖并需 `confirm=true`。
- **API 令牌与限流**：引导令牌管理、写权限令牌、SHA-256 哈希存储、吊销即时生效；每令牌固定窗口限流（默认 120 次/分钟）。
- **部署物**：`Dockerfile`、`docker-compose.yml`、`deploy/finance-suite.service`、备份 service/timer；`scripts/backup.sh`、`scripts/restore-drill.sh`、`scripts/smoke.py`。
- **文档**：`docs/api.md`、`docs/decisions.md`、`docs/delivery.md`、`docs/native-build-eval.md`、本 README 与 [0.1.0 release notes](docs/release-notes/v0.1.0.md)。

### 技术要点

- 周期推算只在 `internal/cycle` 实现，客户端不做日期运算。
- 幂等由客户端 `id` 去重与 `transactions(occurrence_id) WHERE status <> 'void'` 部分唯一索引双重保证。
- 并发控制使用 `version` + `ETag` + `If-Match`，缺失返回 `412`、过期返回 `409`。
- `price_versions` 与 `change_events` 只追加不修改，历史可追溯。

### 验证

- `go test ./...`：11 个含测试的包全部通过，`-v` 统计 72 个测试（含子测试）。
- `golangci-lint run ./...`：0 issues，使用仓库内配置，无 `//nolint` 豁免。
- `CGO_ENABLED=0 go build`：成功，产物 16 MB。

### 未验证

Docker 镜像构建与 compose 启动、systemd 实际启动、真实 SMTP 投递、10 万笔以上数据量压测、iOS / Android 客户端构建、Safari / Firefox 浏览器兼容。详见 [release notes](docs/release-notes/v0.1.0.md)。

[0.1.0]: https://github.com/rock339/duebook/releases/tag/v0.1.0
[0.1.1]: https://github.com/rock339/duebook/releases/tag/v0.1.1
