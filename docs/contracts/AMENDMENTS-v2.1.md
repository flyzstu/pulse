# Pulse API Contract — v2.1 Amendments

本文件是 v2.0 → v2.1 的全部修订。v2.1 是**增量版本**：新增消息回复（thread）能力，不破坏既有契约。

## 1. 消息回复 `[FROZEN]`

- 新表 `message_replies`：回复不是消息，不扇出到任何送达目的地或 Web Push，不出现在收件箱列表。
- 新端点：
  - `POST /api/v1/messages/{message_id}/replies` — 创建回复。
  - `GET /api/v1/messages/{message_id}/replies` — 分页列出回复（`created_at ASC, id ASC`，不透明 cursor；`limit` 1–200，默认 50）。
- **双轨认证**（该端点自带认证，不在 dashboardAuth 之后）：
  - 频道 Bearer token → `author_kind=agent`，`author_label` 为令牌 label 快照；
  - 浏览器 session → `author_kind=user`；session 写请求沿用双提交 CSRF（`X-CSRF-Token` + 同源校验）。
  - Bearer 与 session 同时存在时 Bearer 优先（agent 身份）。
- `Message` 新增 `reply_count`（整数，只读）。
- 新事件类型 `message.replied`：aggregate 为父消息；`outbox_events.type` 约束已放开。
- **Agent 回复唤醒线程**：父消息处于 `read` 时翻回 `unread`（`read_at` 清空）；`archived` 保持不变。
- 父消息软删除后：回复随 FK `ON DELETE CASCADE` 物理删除；replies 端点对未知/已删除父消息返回 404。
- 请求校验：`body` 必填 1–20000 字符（trim 后非空）；未知字段 400 `invalid_request`。
- Webhook 目的地 payload 的 `message` 对象新增 `id` 字段（agent 收到通知后回复需要父消息 ID）。
