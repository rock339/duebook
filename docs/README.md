# 文档索引

本目录收录 API 契约、决策记录、部署手册与阶段性评估。README 负责"怎么用"，这里负责"为什么这么定"和"细到什么程度"。

## 建议阅读顺序

| 顺序 | 文件 | 什么时候看 |
|---|---|---|
| 1 | [../README.md](../README.md) | 第一次接触项目：定位、核心概念、快速开始、部署与备份 |
| 2 | [release-notes/v0.1.0.md](release-notes/v0.1.0.md) | 评估能不能用：0.1.0 的范围、实测结果与未验证项 |
| 3 | [api.md](api.md) | 要写客户端或脚本：完整端点、错误码、幂等与并发约定 |
| 4 | [decisions.md](decisions.md) | 要改设计：八项关键决策、P0–P3 主动收窄的范围与理由 |
| 5 | [delivery.md](delivery.md) | 要部署运维：Docker / systemd 步骤、备份演练、令牌与限流操作 |
| 6 | [native-build-eval.md](native-build-eval.md) | 要开原生端：iOS / Android 构建链现状与前置条件 |

## 各文件说明

### [api.md](api.md)

`/api/v1` 契约。包含通用约定（金额单位、日期格式、分页、错误结构、幂等、`If-Match` 并发）、分端点表格、请求/响应示例，以及提醒、汇率、备份、导入、报表增强、令牌与限流等分阶段补充。金额一律是最小货币单位整数，不使用浮点。

### [decisions.md](decisions.md)

决策记录，按"决定 / 理由 / 落地状态"三段式写。覆盖单账本、信用卡账单周期深度、静态加密、订阅与周期性收支的边界、试用期收费、汇率源、部署形态、家庭共享八项决策；同时明确列出 P0 主动收窄的九处（固定令牌、单写连接、同币种转账等），以及每个阶段跑出来的实测数据。

### [delivery.md](delivery.md)

交付清单与部署手册。列出交付物清单、已实现范围、已验证项与未验证项，然后给出 Docker Compose、二进制 + systemd、备份与恢复演练、令牌与限流的具体命令。

### [native-build-eval.md](native-build-eval.md)

iOS / Android 构建链评估。结论是当前 Linux 环境两端都不可构建：iOS 受 Xcode 平台限制，Android 缺 JDK/SDK/Gradle 且无 `/dev/kvm`。文中给出补齐步骤、签名与网络要求，并指出开工前应先补 OpenAPI 3.1 契约与令牌刷新方案。

### [release-notes/v0.1.0.md](release-notes/v0.1.0.md)

0.1.0 版本说明。写清本版范围、实测数据、已知限制与未验证项，作为是否可用于真实数据的判断依据。

## 维护约定

- 契约变更先改 `api.md`，再改代码；实现与文档不一致时以文档为准修实现。
- 决策一旦落地只追加新记录，不修改历史条目。
- 新增阶段（如 P4）在 `decisions.md` 追加章节，并在 `CHANGELOG.md` 记录。
- 版本号只在仓库根部 `VERSION` 维护。
