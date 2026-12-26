# Pulse API Contract v2

## Files

- `openapi.yaml`: REST API contract (OpenAPI 3.1.0, v2.1.0)
- `websocket-v1.schema.json`: JSON Schema 2020-12 for client/server WebSocket frames
- `push-payload-v1.schema.json`: Web Push payload
- `AMENDMENTS-v1.2.md` / `AMENDMENTS-v2.0.md` / `AMENDMENTS-v2.1.md`: 修订记录

## Frozen v1 decisions

- 单用户模型，公开 API 不出现 `user_id`。
- 已读状态全局共享。
- 事件 sequence 全局单调 `BIGINT`；允许空洞，客户端不得用整数间隔推断丢失。
- 消息状态转移：`unread↔read`、`unread|read→archived`、`archived→unread|read`。
- `DELETE /messages/{id}` 是软删除，独立于归档。
- REST 权威；WebSocket 只做通知。
- 回放区间 `(after_sequence, through_sequence]`；超出保留期返回 410 或 `server.resync_required`。
- 幂等：同 key 同请求 → 原结果；同 key 不同请求 → 409。
- source key / channel token 明文只展示一次，服务端仅存哈希。

## Frozen v2.0 decisions

- **频道即路由**：频道拥有发送令牌、送达目的地（Bark/ntfy/Webhook）和 Web Push 范围。
- **令牌暗示频道**：`POST /messages` 不再接受路由参数；`channel` 仅作兼容期校验。
- **目的地取代设备级配置**：设备只负责 Web Push 订阅；Bark/ntfy/Webhook 配置在频道上。
- **Web Push 范围**：`push_enabled` + `push_scope(all|selected)` + `channel_push_devices`。
- **设备全局阈值**：`devices.min_priority` 控制该设备接收的最低优先级。
- **定向 = 专用频道**：删除 `devices` 请求字段与 `target_devices`。
- **目的地 config 只写敏感值**：API 返回 `"***"`，PATCH 合并语义。
- 删除来源与 `/sources*`、`/devices/{id}/subscriptions`、`user_settings.push_enabled`。

## Frozen v2.1 decisions

- **消息回复**：`message_replies` 独立表；回复不扇出、不进收件箱。
- **双轨认证**：replies 端点自带认证（Bearer token → agent / session → user），Bearer 优先。
- Agent 回复将 read 父消息翻回 unread；`message.replied` 事件驱动 WS 缓存失效。
- `Message.reply_count` 只读计数；webhook payload 新增 `message.id`。

## Protocol rules

- 仪表盘操作使用 HttpOnly 会话 cookie + 双提交 CSRF。
- 消息摄入使用频道 Bearer token；频道与发送者标签由 token 推导。
- 消息列表排序 `created_at DESC, id DESC`；cursor 不透明、不绑筛选。
- 事件回放使用 `(after_sequence, through_sequence]`。
- WebSocket resume：服务端捕获高水位 H，回放至 H 后转入实时；subscribe 在回放中只延迟确认，不取消回放。
- 客户端只在事件成功应用后推进本地 sequence；重复 event id 幂等。
- Push 订阅必须通过 SSRF 校验。
- WebSocket channel 订阅只是过滤，不扩大授权。

## Implementation notes

- 业务变更与 outbox 事件在同一 PostgreSQL 事务提交。
- 全局 sequence 来自 `outbox_event_sequence`；回滚产生空洞是预期行为。
- `delivery_attempts` 每条目的地或每条订阅一行；唯一索引防止重复扇出。
- 目的地重试上限 10 次，超过置 `failed`。
- core 事件 `source.*` 仅为历史回放保留，v2.0 不再产生。
