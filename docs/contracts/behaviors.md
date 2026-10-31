# Pulse 行为对齐表（behaviors.md）

前后端各自为下表编写测试；任何一侧行为与表格不符即视为缺陷（先查契约，契约没写则修订契约）。

状态：`[FROZEN]` 已在契约中明确；`[PROPOSED]` v1.1 提案，待后端确认。
**v1.2 修订**：B01/B02/B03/B04/B12/B25 已按 AMENDMENTS-v1.2.md 更新（CSRF 双提交、错误码对齐实现、TTL 60s、cursor 不绑筛选、会话 env 模型）；其余行为不变。

| # | 行为断言 | 契约依据 | 后端必须 | 前端必须 |
|---|---|---|---|---|
| B01 | 会话探测：无 cookie `GET /api/v1/session` → 401 `{error:{code:"unauthorized"}}` | v1.0 + AMENDMENTS-v1.2 §2 | 精确 401 + 封套（含 request_id） | 展示"需要登录"屏，不发登录请求 |
| B02 | 会话建立 `[CONVERGED v1.2]`：部署方设 `PULSE_SESSION_TOKEN` 启动建会话（365d）；浏览器手工设 `pulse_session` cookie 后 `GET /api/v1/session` → 200 并 Set-Cookie `pulse_csrf`；无 bootstrap 端点 | AMENDMENTS-v1.2 §5 | env 落库建会话；GET /session 下发 pulse_csrf | 不实现登录界面；401 → 引导屏含 cookie 设置指引 |
| B03 | 变更请求缺/错 `X-CSRF-Token`（与 `pulse_csrf` cookie 不等）或 Origin 非法 → 400 `csrf_failed` | AMENDMENTS-v1.2 §1 | cookie/header 非空 + 常量时间比较 + Origin 校验 | 读 `pulse_csrf` 发 `X-CSRF-Token`；不解析 cookie 值 |
| B04 | 消息列表排序恒为 `created_at DESC, id DESC`；cursor 为不透明字符串 `[CONVERGED v1.2]`（服务端不做筛选指纹绑定） | v1.0 README + AMENDMENTS-v1.2 §4 | 服务端排序 | 不重排、不解析不构造 cursor、不跨筛选复用、筛选变更即重置分页 |
| B05 | `limit` 缺省 30，上限 100；`has_more=true` 时 `next_cursor` 非空 | v1.0 | 一致 | `useInfiniteQuery` 逐页取 |
| B06 | 状态转移合法集：`unread↔read`、`unread\|read→archived`、`archived→unread\|read`；非法转移 → 409 `invalid_transition` | v1.0 | 精确 409 + code | 仅提供合法操作；乐观更新失败回滚重取 |
| B07 | `read→unread` 时 `read_at` 置空；`archived→unread\|read` 时 `archived_at` 置空；`read_at`/`archived_at` 由服务端维护，客户端值被忽略 | v1.0（PATCH 描述） | 维护时间戳 | 忽略请求体中的时间字段（本就不发） |
| B08 | `DELETE /messages/{id}` 软删除：列表与回放 API 均不再返回；与 archived 独立 | v1.0 | 过滤已删除 | UI 区分删除与归档 |
| B09 | 读状态全局共享：设备 A PATCH read 后，设备 B 通过 WS `message.read` 事件 + REST 重取看到已读 | v1.0 README | 广播事件 | 事件→缓存失效→回源 REST |
| B10 | 事件 sequence 全局单调、允许空洞；重复投递（相同 event id）必须幂等 | v1.0 README | 至少一次投递 | event id 去重 + sequence 只进不退 |
| B11 | `client.resume{after_sequence}` → 服务端补发 `(after, H]` 再 `server.resumed{has_more}`；`has_more=true` 时客户端用 `GET /events?after_sequence&through_sequence` 续拉 | v1.0 | 捕获高水位 H，补发期间缓冲新事件 | 逐页应用后再进入实时 |
| B12 | `after_sequence` 早于保留期 → `GET /events` 返回 410 `cursor_expired`，且 WS 回放发 `server.resync_required{reason:"cursor_expired"}`（双通道均已实现）；客户端随后全量 REST 重同步 | AMENDMENTS-v1.2 §2 `[CONVERGED]` | 410 + resync_required 保持一致 | 收到即 invalidate 全部查询 |
| B13 | `GET /api/v1/events` 按 sequence 升序、limit 上限 500 | v1.0 | 一致 | 200/页续拉 |
| B14 | 来源创建响应含一次性 `api_key`；`GET/PATCH` 不再返回 | v1.0 | 只在 201 返回 | 只展示一次，不持久化 |
| B15 | `POST /api/v1/sources/{id}/rotate-key` 返回新明文 key + `key_prefix`；旧 key 立即失效 | v1.0 | 一次响应 | 一次性展示+复制 |
| B16 | `DELETE /api/v1/sources/{id}` 为软停用（`enabled=false`），来源仍出现在列表 | v1.0 | 软停用 | 提示"停用"而非"删除" |
| B17 | 删除仍被消息引用的频道 → 409 `channel_in_use` | v1.0 | 精确 409 + code | 展示对应文案 |
| B18 | `POST /api/v1/devices/register` 以 `(session, installation_id)` 幂等：同 installation_id → 200 刷新，新 id → 201 | v1.0 | 200/201 语义 | 本地持久化 installation_id |
| B19 | 撤销设备（DELETE）同时移除该设备的 push subscriptions | v1.0 | 级联删除 | 列表即时更新 |
| B20 | push 订阅 upsert 以 `endpoint` 幂等：同端点 200 更新，新端点 201 | v1.0 | 200/201 语义 | 请求用 `expirationTime`（响应为 `expiration_time`） |
| B21 | push payload 符合 `push-payload-v1.schema.json`；未知字段客户端忽略；点击跳转 `/inbox/{message_id}` | AMENDMENTS §3 | 发送合 Schema JSON | SW 防御性解析 + 跳转 |
| B22 | `POST /api/v1/messages` 仅接受 `Authorization: Bearer <source key>`；携带仪表盘 cookie 但无 source key → 401 | v1.0 | 双轨认证隔离 | 仪表盘无创建消息入口 |
| B23 | `Idempotency-Key` 重放同请求 → 200 返回原结果；同 key 不同内容 → 409 `idempotency_conflict` | v1.0 + AMENDMENTS §4 | 实现幂等 | （集成方行为，前端无入口） |
| B24 | `[REMOVED by v1.2 §2]` 后端未实现限流，429/`rate_limited`/`Retry-After` 断言作废；未来引入限流须先提契约修订 | AMENDMENTS-v1.2 §2 | — | 不实现 429 专属 UI（归入通用错误处理） |
| B25 | `POST /api/v1/ws-ticket`：单次、60s TTL；无效 ticket 的 upgrade → HTTP 401 | AMENDMENTS-v1.2 §3 `[FROZEN]` | 一次性校验 | 每次连接新取 ticket，不缓存 |
| B26 | 服务端按 `heartbeat_interval_seconds` 期待 `client.ping`；2× 间隔无 ping → 断开 | AMENDMENTS §1 | 断开空闲连接 | 按 interval 发 ping；一轮无 pong 主动重连 |
| B27 | `GET/PUT` 无关端点不越权：所有 `/api/v1/*`（除 healthz/readyz/ws bootstrap）无会话 → 401 | v1.0 | 全局拦截 | 401 → 全局未登录屏 |
| B28 | Settings PATCH 部分更新：只传 `theme` 不影响 `default_channel` 等；`quiet_hours: null` 合法 | v1.0 | minProperties 语义 | 只发变更字段 |

---

## 联调验收清单（双方共同跑一遍）

1. 双设备同步：手机（或第二浏览器）标已读 → 桌面 2s 内列表与角标更新（B09）
2. 断线恢复：杀掉服务端 WS → 前端指数退避重连 → 期间服务端产生的变更在重连后通过 resume 补发（B10/B11）
3. 分页耗尽：翻到底后 `has_more=false`，UI 显示"已经到底了"（B05）
4. 历史过期：把 `after_sequence` 设为 1 → 410 → 前端全量重同步成功（B12）
5. 密钥轮换：轮换后旧 key 的集成请求 401，新 key 201（B15）
6. 频道占用：删除有消息的频道 409，前端提示精确文案（B17）
7. 推送全链路：真实 VAPID 推送送达 → 通知展示 → 点击聚焦并跳转消息详情（B21）
