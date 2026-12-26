# Pulse API Contract — v1.1 Amendments

本文件是 v1.0 → v1.1 的全部修订内容。**契约正文以 `openapi.yaml` / `websocket-v1.schema.json` / 本文件三者合并为准。**

每条修订标注状态：

- `[FROZEN]` — 已定，任何一方不得复议；实现必须遵守。
- `[PROPOSED]` — 前端已按此实现，后端可提出复议；复议通过则修订本文件，前端随后调整（改动已隔离在单点文件，成本低）。

---

## 1. Realtime WebSocket 端点 `[FROZEN；TTL 30s 已被 v1.2 §3 修正为 60s]`

**v1.0 缺口**：契约只定义了 `POST /api/v1/ws-ticket`，未定义 WS 连接端点与 ticket 传递方式。

**v1.1 约定**（已写入 openapi.yaml `x-realtime` 扩展）：

- 连接：`GET {origin}/api/v1/ws?ticket=<ticket>`
- ticket：单次使用，TTL 30 秒；无效/过期 ticket → HTTP 401（upgrade 阶段拒绝）
- 心跳：`server.connected.data.heartbeat_interval_seconds`（≥5）告知客户端间隔；客户端按该间隔发送 `client.ping`；服务端若 **2× 间隔**内未收到任何 `client.ping`，应断开连接（客户端会指数退避重连）
- 其余协议（resume/replay/resumed/resync_required/sequence 语义）沿用 v1.0，不变

## 2. CSRF 机制 `[SUPERSEDED by v1.2 §1]`

> **v1.2 已以双提交 cookie（`pulse_csrf` + `X-CSRF-Token`，400 `csrf_failed`）取代本节约定。以下原文仅存档，不再有效。**

**v1.0 缺口**：README 要求"状态变更需 CSRF 防护"但未定义机制。

**v1.1 约定**：

- 所有仪表盘变更请求（POST/PATCH/DELETE）**必须携带** `X-Requested-With: Pulse` 请求头；服务端校验缺失时返回 `403`，`error.code = "csrf_required"`。
- Cookie 属性：`HttpOnly; Secure; SameSite=Lax`。
- `[PROPOSED]` 后端可在此基础上升级为双提交 token 或 Origin 校验，但**必须保留** `X-Requested-With` 校验作为兼容底线，且拒绝时 `error.code` 仍为 `csrf_required`。

前端实现：`src/api/client.ts`（所有请求统一携带该头）。

## 3. Web Push payload 格式 `[FROZEN]`

**v1.0 缺口**：push 通知体是服务端 → 推送服务 → Service Worker 的传递内容，格式未定义。

**v1.1 约定**：见 `push-payload-v1.schema.json`。要点：

- 字段：`message_id`（必填，uuid）、`title`（≤200）、`body`（纯文本，≤500）、`priority`、`channel`
- Service Worker 行为：`title`/`body` 用于通知展示；`tag = message_id`（同消息去重）；点击跳转 `/inbox/{message_id}`
- 未知字段必须忽略（加性演进）；字段缺失时 SW 降级为通用通知
- Quiet hours 由**服务端**执行：免打扰时段内服务端自行决定不发或降级推送，客户端无对应逻辑

## 4. 错误 `code` 稳定枚举 `[SUPERSEDED by v1.2 §2]`

> **v1.2 已按参考实现重新定案错误码清单（`unauthorized`/`csrf_failed` 等），下表作废。现行清单见 AMENDMENTS-v1.2.md §2 与 openapi.yaml `x-error-codes`。**

**v1.0 缺口**：`error.code` 是自由字符串，前端需要按 code 分支处理（如 409 的两种含义），字符串不稳定会导致前端分支失效。

**v1.1 约定**：见 openapi.yaml `x-error-codes`。清单内 code 为稳定值，**不得重命名**；后端可新增，不可修改。完整表：

| HTTP | code | 场景 |
|---|---|---|
| 400 | `invalid_cursor` | cursor 格式非法 |
| 400 | `cursor_mismatch` | cursor 与当前筛选不匹配 |
| 401 | `unauthenticated` | 无/无效会话 |
| 403 | `csrf_required` | 变更请求缺 X-Requested-With |
| 404 | `not_found` | 资源不存在 |
| 409 | `invalid_transition` | 消息状态非法转移 |
| 409 | `idempotency_conflict` | 同 Idempotency-Key 不同内容 |
| 409 | `name_conflict` | 来源重名 |
| 409 | `slug_conflict` | 频道 slug 重复 |
| 409 | `channel_in_use` | 频道仍被消息引用 |
| 410 | `cursor_expired` | 事件回放游标超出保留期 |
| 422 | `validation_failed` | 请求校验失败 |
| 429 | `rate_limited` | 限流（带 Retry-After） |
| 500 | `internal_error` | 服务端错误 |

## 5. 事件保留期 `[PROPOSED]`

客户端 resume 依赖 `GET /api/v1/events` 的可回放窗口。提议服务端保留**最近 ≥1000 条事件或 ≥24 小时**（两者取大），超出后返回 410 / `server.resync_required`。具体数值由后端按存储成本确定，但必须写入部署文档供前端调参。

## 6. 会话建立方式 `[SUPERSEDED by v1.2 §5]`

> **v1.2 已定案为 `PULSE_SESSION_TOKEN` 环境变量 + 浏览器手工设 cookie 模型，本节 bootstrap 端点提案作废。详见 AMENDMENTS-v1.2.md §5。**

**v1.0 缺口**：单用户模型无登录端点，会话如何建立未定义。

**v1.1 提案**：后端提供一次性引导端点

- 环境变量 `PULSE_BOOTSTRAP_TOKEN`（部署时设置；未设置时该端点必须 404）
- `GET /api/v1/session/bootstrap?token=<env 值>` → `204` + `Set-Cookie: pulse_session=...; HttpOnly; Secure; SameSite=Lax; Max-Age=30d`
- 浏览器访问一次即建立会话；之后契约既有 `GET/DELETE /api/v1/session` 正常工作

后端可复议其他建立方式（如反代 Basic Auth），但**不得新增契约外认证端点语义**。

## 7. 未修订事项

v1.0 README 的全部 frozen decisions 原样保留：单用户模型、全局已读状态、全局 sequence（空洞合法）、密钥只显示一次且存哈希、消息创建需 `Idempotency-Key`、列表排序 `created_at DESC, id DESC`、软删除独立于归档、REST 权威 / WS 通知。
