# Pulse API Contract — v1.2 Amendments

本文件是 v1.1 → v1.2 的全部修订内容。**契约正文以 `openapi.yaml` / `websocket-v1.schema.json` / `push-payload-v1.schema.json` / 本文件合并为准；v1.1 与 v1.2 冲突处一律以 v1.2 为准。**

v1.2 的唯一目标：**把契约与参考实现（pulse-server Go 后端，已通过 Phase 1-6 集成测试）对齐**。v1.1 的 CSRF 机制与错误码清单是提案先行、实现未跟进的产物；v1.2 按真实实现重新定案。

每条修订标注状态：

- `[FROZEN]` — 已定，任何一方不得复议；实现必须遵守。
- `[CONVERGED]` — 以前端存在为事实、后端实现为基准达成一致；双方行为已由 v1.2 联调测试锁定。

---

## 1. CSRF 机制：双提交 Cookie `[FROZEN]`

取代 v1.1 §2（`X-Requested-With` 约定作废，`csrf_required` 错误码作废）。

**机制**（与 pulse-server `internal/httpapi/auth.go` 实现逐条对应）：

- `pulse_csrf` 是**非 HttpOnly** cookie（JS 必须可读），由会话建立时与 `GET /api/v1/session` 响应 Set-Cookie 下发；值为 `hex(sha256("pulse-csrf:" + session_token))`，客户端**不解析、不生成**，原样回传。
- 所有仪表盘变更请求（POST/PATCH/DELETE）**必须**携带 `X-CSRF-Token` 请求头，值等于 `pulse_csrf` cookie。
- 服务端校验（三条件同时满足才放行）：cookie 非空、header 非空、`constant-time` 比较相等，**且** `Origin` 头同源或在 `PULSE_ALLOWED_ORIGINS` 白名单内。
- 失败一律 **`400`** + `error.code = "csrf_failed"`（注意：不是 v1.1 写的 403；无/无效会话仍是 `401 unauthorized`）。
- `pulse_session` cookie 属性：`HttpOnly; Secure; SameSite=Strict`；`pulse_csrf` 同为 `Secure; SameSite=Strict`（无 HttpOnly）。

前端实现：`src/api/client.ts` 从 `document.cookie` 读 `pulse_csrf` 并统一注入 `X-CSRF-Token`。

## 2. 错误码清单 v1.2 `[CONVERGED]`

取代 v1.1 §4。原则：**清单 = 后端真实返回值**。v1.1 中后端从未实现或名称不符的条目已删除/改名；后端实际存在但 v1.1 遗漏的条目已补入。

| HTTP | code | 场景 | v1.1 名称 |
|---|---|---|---|
| 400 | `csrf_failed` | CSRF 校验失败（含 Origin 校验） | ~~403 `csrf_required`~~ |
| 400 | `invalid_request` | 请求体/参数格式非法（通用） | （遗漏） |
| 400 | `invalid_cursor` | cursor 格式非法 | 不变 |
| 401 | `unauthorized` | 无/无效会话或 Source Key | ~~`unauthenticated`~~ |
| 404 | `not_found` | 资源不存在 | 不变 |
| 409 | `invalid_transition` | 消息状态非法转移（如 archived→archived） | 不变 |
| 409 | `idempotency_conflict` | 同 Idempotency-Key 不同内容 | 不变 |
| 409 | `channel_in_use` | 频道仍被消息引用**或**是默认频道 | 不变（语义扩充） |
| 409 | `conflict` | 频道 slug 重复 / 来源冲突（通用 409） | ~~`slug_conflict`/`name_conflict`~~ |
| 410 | `cursor_expired` | 事件回放游标超出保留期 | 不变 |
| 422 | `validation_failed` | 请求校验失败 | 不变 |
| 422 | `invalid_status` | status 值不在 enum 内（格式层） | （遗漏） |
| 422 | `invalid_channel` | 目标频道不存在 | （遗漏） |
| 422 | `invalid_device` | 设备注册参数非法 | （遗漏） |
| 422 | `invalid_endpoint` | push endpoint 未过 SSRF 校验 | （遗漏） |
| 422 | `encryption_unavailable` | 服务端未配置订阅加密密钥 | （遗漏） |
| 500 | `internal_error` | 服务端错误 | 不变 |
| 503 | `not_ready` | readiness 探测失败（DB 不可用） | （遗漏） |
| — | `network_error` | 仅客户端传输层分类，服务端永不返回 | 不变 |

**有意的删除**（后端从未实现，且不在 v1.2 范围内补做）：

- ~~`rate_limited` / 429 / Retry-After~~ — 后端无限流中间件。
- ~~`cursor_mismatch`~~ — cursor 与筛选指纹未绑定（见 §4）。

**状态转移语义澄清**：`422 invalid_status` 是格式校验（status 值不在 unread/read/archived 内）；`409 invalid_transition` 是状态机校验（值合法但转移被禁止，如 `read → archived` 以外的 archived 变更路径）。两者并存，语义不同。

**参数级 400 细分码**（审计补录，代码审计时对照实现逐一核实）：`invalid_id` / `invalid_limit` / `invalid_query` / `invalid_filter` / `invalid_sequence` / `invalid_source_id` / `invalid_starred` / `invalid_idempotency_key` / `invalid_priority` / `invalid_created_after` / `invalid_created_before` —— 均为请求参数格式校验失败，语义见 openapi.yaml `x-error-codes` 注释；客户端统一按 400 通用校验错误处理即可，不建议逐码分支。

**响应封套补充**（v1.1 未写、后端一直如此返回）：`error.request_id`（UUID）为必填字段，客户端上报故障时必须携带。

## 3. WebSocket ticket TTL：60 秒 `[FROZEN]`

取代 v1.1 §1 中的 "TTL 30 秒"（该值为笔误：后端 `ws_tickets` 表写入 `interval '60 seconds'`，v1.0 契约亦为 60s）。其余 v1.1 §1 内容（单次使用、upgrade 阶段 401 拒绝、心跳 ≥5s 按 `heartbeat_interval_seconds`、2× 间隔无 ping 断开）不变。参考实现的心跳间隔为 30s，处于约定范围内。

## 4. 列表 Cursor 不绑定筛选 `[CONVERGED]`

v1.1 B04 断言 "cursor 与筛选指纹绑定，复用旧 cursor 于新筛选 → 400 `cursor_mismatch`"；参考实现未做指纹绑定。v1.2 收敛为：

- cursor 是不透明字符串，客户端原样回传（不解析、不构造、不跨筛选复用）。
- 排序恒为 `created_at DESC, id DESC`（v1.0 FROZEN，不变）。
- **前端**换筛选必须重置分页（换 queryKey），不依赖服务端 cursor 校验。

## 5. 会话建立：`PULSE_SESSION_TOKEN` 环境变量 `[CONVERGED]`

取代 v1.1 §6 的 bootstrap 端点提案（后端按"部署方建立会话"模型实现，无 `/session/bootstrap` 路由）：

- 部署方设置 `PULSE_SESSION_TOKEN` 环境变量；服务启动时以其 sha256 落库建会话（365 天有效期）。
- 浏览器**手工设置** cookie：`pulse_session=<env 值>`（部署文档提供一行 `document.cookie` 脚本）；随后 `GET /api/v1/session` 正常工作并下发 `pulse_csrf`。
- `DELETE /api/v1/session` 撤销当前会话并清 cookie（204）。
- 前端不实现登录界面：401 → 全局未登录引导屏（含 cookie 设置指引），与 v1.1 B02 的前端行为一致。

## 6. Web Push payload `[FROZEN，v1.1 §3 维持]`

参考实现（worker 构造的 payload）与 `push-payload-v1.schema.json` 逐字段一致（`message_id`/`title`/`body`/`priority`/`channel`），v1.1 §3 全部内容原样生效，v1.2 无修订。

## 7. 未修订事项

v1.1 §7 所列 v1.0 FROZEN decisions 全部继续有效：单用户模型、全局已读状态、全局 sequence（空洞合法）、密钥只显示一次且存哈希、消息创建需 `Idempotency-Key`、软删除独立于归档、REST 权威 / WS 通知。
