# 交付清单与部署手册（P0–P3）

日期：2026-12-15
范围：`/workspace/finance-suite`，单用户自托管记账 + 订阅管理。

## 1. 交付物

| 类别 | 文件 |
|---|---|
| 服务端 | `cmd/server`、`internal/{api,store,cycle,money,fx,importer,backup,scheduler,mailer,ratelimit,domain}` |
| 迁移 | `internal/store/migrations/0001_p0.sql` … `0004_p3.sql` |
| Web | `web/{index.html,app.js,styles.css}`，Vue 3 本地 vendored，无 UI 库 |
| 部署 | `Dockerfile`、`docker-compose.yml`、`.dockerignore`、`.env.example`、`deploy/finance-suite.service`、`deploy/finance-suite-backup.{service,timer}` |
| 脚本 | `scripts/backup.sh`、`scripts/restore-drill.sh`、`scripts/smoke.py`、`Makefile` |
| 文档 | `docs/api.md`、`docs/decisions.md`、`docs/native-build-eval.md`、本文件 |

## 2. 已实现

- **P0**：16 张核心表；`/api/v1` 契约；账户/分类/交易/转账/订阅/occurrence CRUD；幂等落账；If-Match；预算与报表；Vue3 Web。
- **P1**：站内提醒与调度器、可选 SMTP 邮件；Frankfurter 汇率自动拉取与缓存；加密备份/恢复；缺汇率交易可落单与补录。
- **P2**：支付宝/微信/通用 CSV 导入（GB18030、字段映射、去重、预览确认）；月度趋势、分类同比、订阅年化、现金流实际与预测；Web 报表页与导入界面。
- **P3**：Docker/Compose 与 systemd 部署物；定时备份与恢复演练脚本；导入预览逐行改分类；API 令牌管理（哈希存储、吊销）；每令牌限流；交付清单。

## 3. 已验证（实测）

| 项目 | 结果 |
|---|---|
| 单元测试 | 72 个（含子测试）全部通过 |
| 静态检查 | `golangci-lint run ./...` → 0 issues |
| 覆盖率 | importer 81.2%、ratelimit 81.8%、fx 80.5%、cycle 83.1%、money 94.4%、backup 73.1%、scheduler 50.5%、store 45.4% |
| 加密备份脚本 | `/tmp/backups/ledger-20261215-004855.json`，37,190 字节，encrypted=yes |
| 恢复演练 | 独立临时库恢复 70 行；accounts=3、transactions=6；演练后生产库未变 |
| 令牌生命周期 | 创建 201、普通令牌访问数据 200、非引导令牌管理 403、吊销 204、吊销后 401 |
| 限流 | `RATE_LIMIT_PER_MIN=5` 下第 6 次请求返回 429 `rate_limited` |
| 逐行改分类 | API PATCH 200，批次详情显示新分类；Web 3 个行内选择器，PATCH 200 |
| 2,000 行导入 | 预览 210ms / 提交 277ms，写入 2000 笔 |
| 报表（2000 笔） | trend 5ms、cashflow 5ms、categories/compare 4ms |
| Web | 报表、导入、提醒、备份页均渲染；Chrome headless 1440/390 无横向溢出、0 控制台错误 |
| systemd | `systemd-analyze verify` 通过语法检查，仅提示 `/usr/local/bin/*` 尚未安装（预期） |
| 静态二进制 | `CGO_ENABLED=0 go build` 成功，产物 16 MB（与 Docker 构建路径一致） |

## 4. 未验证与原因

| 项目 | 原因 |
|---|---|
| Docker 镜像构建 / compose up | 当前环境无 docker、podman，无法执行 `docker build` 与容器健康检查；compose YAML 也没有 YAML 解析器可校验 |
| systemd 实际启动 | 沙箱没有 systemd init，只能做 unit 语法校验 |
| 邮件真实投递 | 无 SMTP 账号；仅用假 Sender 单测消息构造与调度 |
| iOS / Android 构建 | Linux 无 Xcode；无 JDK/Android SDK，详见 `native-build-eval.md` |
| 10 万笔以上压测 | 当前只测到 2 万笔报表与备份；2 万笔恢复约 9.3 秒 |
| 多实例限流 | 限流为进程内固定窗口，多实例部署时各自计数 |
| 浏览器矩阵 | 只验证 Chrome headless；Safari/Firefox 未测 |
| 令牌管理 UI | 仅提供 API，Web 只保留引导令牌输入框 |

## 5. 部署：Docker Compose

```bash
cp .env.example .env
# 编辑 .env：至少把 API_TOKEN 改成 openssl rand -hex 32
docker compose up -d --build
curl -fsS http://127.0.0.1:8080/api/v1/healthz
```

- 数据在命名卷 `ledger-data` 的 `/data/ledger.db`；容器以 uid 10001 运行。
- 反向代理（Caddy/Nginx）负责 HTTPS；原生端与 Web 都走同一地址。
- 升级：`docker compose build && docker compose up -d`；迁移在启动时自动执行。

## 6. 部署：二进制 + systemd

```bash
go build -trimpath -o bin/server ./cmd/server
sudo useradd --system --home /var/lib/finance-suite --shell /usr/sbin/nologin finance-suite
sudo install -m 0755 bin/server /usr/local/bin/finance-suite
sudo install -m 0755 scripts/backup.sh /usr/local/bin/finance-suite-backup
sudo install -d /usr/share/finance-suite && sudo cp -r web/* /usr/share/finance-suite/
sudo install -d -o finance-suite -g finance-suite /var/lib/finance-suite /var/backups/finance-suite
sudo install -d /etc/finance-suite
sudo install -m 0600 .env /etc/finance-suite/env
sudo cp deploy/finance-suite.service deploy/finance-suite-backup.service \
        deploy/finance-suite-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now finance-suite.service finance-suite-backup.timer
```

- `finance-suite.service` 只监听 `127.0.0.1:8080`，由反向代理暴露 HTTPS。
- `ProtectSystem=strict` + `ReadWritePaths=/var/lib/finance-suite`，运行用户无 shell。
- 备份 timer 每天 03:30，`Persistent=true` 会补跑错过的任务。

## 7. 备份与恢复演练

```bash
# 手动备份（加密）
API_BASE=http://127.0.0.1:8080/api/v1 \
API_TOKEN="$BOOTSTRAP_TOKEN" \
BACKUP_DIR=/var/backups/finance-suite \
BACKUP_PASSPHRASE='至少八位的口令' \
./scripts/backup.sh

# 用最新备份做演练：启动临时实例 + 临时数据库，不动生产
BACKUP_DIR=/var/backups/finance-suite \
BACKUP_PASSPHRASE='至少八位的口令' \
./scripts/restore-drill.sh
```

- 备份保留 14 天，可用 `KEEP_DAYS` 调整；同时写 `.sha256` 校验文件。
- 演练脚本自动选空闲端口、临时目录，恢复后校验账户数与交易可读性，退出即清理。
- 忘记口令无法恢复，口令不要与备份放在同一目录。

## 8. 令牌与限流运维

```bash
# 用引导令牌创建长期令牌（明文只返回一次）
curl -fsS -X POST http://127.0.0.1:8080/api/v1/api-tokens \
  -H "Authorization: Bearer $BOOTSTRAP_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"ci"}'

# 吊销
curl -fsS -X DELETE http://127.0.0.1:8080/api/v1/api-tokens/<id> \
  -H "Authorization: Bearer $BOOTSTRAP_TOKEN"
```

- `API_TOKEN` 是引导令牌，只用于初始化与令牌管理；日常客户端使用创建的令牌。
- 限流默认 120 次/分钟/令牌；`RATE_LIMIT_PER_MIN=0` 关闭。超限返回 429 与 `Retry-After`。

## 9. 原生端

结论未变：当前环境 iOS 与 Android 都不可构建。iOS 需要 macOS + Xcode；Android 需要 JDK 17 + SDK 35 + Gradle，且本机没有 `/dev/kvm`。步骤见 [native-build-eval.md](native-build-eval.md)。
