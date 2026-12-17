# Pulse 行为对齐表（behaviors.md）

前后端各自为下表编写测试；任何一侧行为与表格不符即视为缺陷（先查契约，契约没写则修订契约）。

状态：`[FROZEN]` 已在契约中明确。**v2.0 重写**：来源（source）与设备级投递配置已删除，频道成为唯一路由对象。

| # | 行为断言 | 契约依据 | 后端必须 | 前端必须 |
|---|---|---|---|---|
| B01 | 会话探测：无 cookie `GET /api/v1/session` → 401 `{error:{code:"unauthorized"}}` | v1.0 + AMENDMENTS-v1.2 §2 | 精确 401 + 封套（含 request_id） | 展示"需要登录"屏，不发登录请求 |
| B02 | 会话建立：部署方设 `PULSE_SESSION_TOKEN` 启动建会话（365d）；浏览器设 `pulse_session` 后 `GET /api/v1/session` → 200 并 Set-Cookie `pulse_csrf` | AMENDMENTS-v1.2 §5 | env 落库建会话；GET /session 下发 pulse_csrf | 不实现登录界面；401 → 引导屏 |
| B03 | 变更请求缺/错 `X-CSRF-Token` 或 Origin 非法 → 400 `csrf_failed` | AMENDMENTS-v1.2 §1 | cookie/header 非空 + 常量时间比较 + Origin 校验 | 读 `pulse_csrf` 发 `X-CSRF-Token` |
| B04 | 消息列表排序恒为 `created_at DESC, id DESC`；cursor 为不透明字符串；筛选变更即重置分页 | AMENDMENTS-v1.2 §4 | 服务端排序 | 不解析/不跨筛选复用 cursor |
| B05 | `limit` 缺省 30，上限 100；`has_more=true` 时 `next_cursor` 非空 | v1.0 | 一致 | `useInfiniteQuery` 逐页取 |
| B06 | 状态转移合法集：`unread↔read`、`unread\|read→archived`、`archived→unread\|read`；非法 → 409 `invalid_transition` | v1.0 | 精确 409 + code | 仅提供合法操作；失败回滚 |
| B07 | `read→unread` 清 `read_at`；`archived→unread\|read` 清 `archived_at`；时间戳由服务端维护 | v1.0 | 维护时间戳 | 不发送时间字段 |
| B08 | `DELETE /messages/{id}` 软删除：列表与回放均不再返回；与 archived 独立 | v1.0 | 过滤已删除 | UI 区分删除与归档 |
| B09 | 读状态全局共享：设备 A PATCH read 后，设备 B 通过 WS `message.read` + REST 看到已读 | v1.0 | 广播事件 | 事件→缓存失效→回源 |
| B10 | 事件 sequence 全局单调、允许空洞；相同 event id 必须幂等 | v1.0 | 至少一次投递 | 按 event id 去重、sequence 只进不退 |
| B11 | `client.resume{after_sequence}` → 补发 `(after, H]` 再 `server.resumed{has_more}`；`has_more=true` 时用 `GET /events` 续拉 | v1.0 | 捕获高水位 H | 逐页应用后再进入实时 |
| B12 | `after_sequence` 早于保留期 → `GET /events` 410 `cursor_expired` 或 WS `server.resync_required` | AMENDMENTS-v1.2 §2 | 双通道一致 | 全量 REST 重同步 |
| B13 | `GET /api/v1/events` 按 sequence 升序、limit 上限 500 | v1.0 | 一致 | 200/页续拉 |
| B14 | `POST /messages` 仅接受频道令牌（Bearer）；令牌 → 频道，请求体不能指定来源；令牌可吊销/轮换 | v2.0 §1/§3 | channel_tokens 查询；撤销即 401 | 频道详情管理令牌，明文只展示一次 |
| B15 | `POST /messages` 幂等：同 token 同 key 同 body → 200 原结果；不同 body → 409 `idempotency_conflict`；不同 token 同 key 互不影响 | v1.0 + v2.0 §3 | `(token_id, idempotency_key)` 唯一 | 发送端复用同一字节重试 |
| B16 | `channel` 兼容字段：等于令牌频道 → 接受；不等 → 409 `channel_conflict`；省略 → 正常 | v2.0 §3 | 校验后忽略 | 新版本不再发送该字段 |
| B17 | 频道创建可同时提交 destinations / push 配置 / issue_token，单事务原子完成 | v2.0 §1/§3/§4 | 201 + channel + destinations + 一次性 token | 创建成功后展示一次 token |
| B18 | 删除仍被活跃消息引用的频道 → 409 `channel_in_use`；删除后 tokens/destinations/push 关系级联删除 | v1.0 + v2.0 | 精确 409 + 级联 | 展示对应文案 |
| B19 | 目的地列表/详情的 config 必须脱敏：`device_key`/`bark_key`/`token`/`url`/`webhook_url`/`headers` 值为 `"***"` | v2.0 §4 | 永不明文返回 | 编辑时 `"***"` 视为未修改 |
| B20 | 目的地 PATCH 合并语义：省略键不变、`"***"` 不变、`null` 删除；类型变更后按新类型校验必填键 | v2.0 §4 | 服务端合并 | 只提交变更字段 |
| B21 | 目的地测试：`POST .../destinations/{id}/test` → 200 `{success:true}` 或 422 `test_failed` + 远端原因 | v2.0 §4 | 直接调用对应 sender | 展示远端错误 |
| B22 | Web Push 范围：`push_enabled=false` → 0 条订阅 attempt；`push_scope=all` → 所有启用设备；`selected` → 仅名单内设备 | v2.0 §5 | 按频道范围扇出 | 频道详情可修改范围 |
| B23 | 设备 `min_priority`：消息优先级低于设备阈值 → 不发该设备的 Web Push | v2.0 §5 | SQL 比较 priority rank | 设备页可设置 |
| B24 | 目的地 `min_priority`：低于阈值 → 不创建该目的地 attempt | v2.0 §4 | SQL 比较 priority rank | 目的地表单可设置 |
| B25 | 每条目的地独立 attempt：Bark 成功、ntfy 失败时只重试 ntfy；超过 10 次置 `failed` + `completed_at` | v2.0 §4 | 一对一 attempt + 重试上限 | 无感知 |
| B26 | `POST /messages` 不再接受 `devices`；定向通过专用频道实现 | v2.0 §6 | 未知字段 400 | 不提供按消息选设备 |
| B27 | push payload 符合 `push-payload-v1.schema.json`；有合法 `click_url` 时优先跳转该目标，否则回退 `/inbox/{message_id}` | AMENDMENTS §3 | 发送合 Schema JSON；按字节上限优先裁剪正文、必要时丢弃 `click_url` | SW 防御性解析、协议校验、ACK 回退与跳转 |
| B28 | `POST /api/v1/ws-ticket`：单次、60s TTL；无效 ticket → 401 | AMENDMENTS-v1.2 §3 | 一次性校验 | 每次连接新取 ticket |
| B29 | 服务端按 `heartbeat_interval_seconds` 期待 `client.ping`；2× 间隔无 ping 断开 | AMENDMENTS §1 | 断开空闲连接 | 按 interval 发 ping |
| B30 | Settings PATCH 部分更新：只传 `theme` 不影响 `default_channel`；`quiet_hours: null` 合法 | v1.0 | minProperties 语义 | 只发变更字段 |

---

## 联调验收清单

1. 频道创建：一次提交 slug/name + Web Push 指定设备 + Bark/ntfy 目的地 + issue_token → 201；token 只出现一次。
2. 发送：curl 用该 token POST /messages（不带 channel）→ 201，消息落入正确频道，source.name = token label。
3. 兼容：同一 token 带相同 `channel` → 201；带不同 `channel` → 409 `channel_conflict`。
4. 幂等：同 token 同 key 重放 → 200 且不产生第二条消息；换 token 同 key → 201。
5. 扇出：2 个目的地 + 2 台订阅设备（scope=all）→ 4 条 attempt；scope=selected 只选 1 台 → 3 条。
6. 阈值：目的地 `min_priority=high` 收到 normal 时 0 条、high 时 1 条；设备阈值同理。
7. 重试：Bark 测试成功、ntfy 指向坏地址 → 只有 ntfy attempt 重试并最终 failed。
8. Web Push：真实 VAPID 推送送达 → 点击通知跳到对应消息详情。
9. 轮换：旧 token 立即 401，新 token 201。
10. 频道删除：有活跃消息 409；软删消息后 204，tokens/destinations 一并消失。
11. 移动端：无来源筛选，频道筛选与消息详情正常。
