# Pulse API Contract — v2.0 Amendments

本文件是 v1.2 → v2.0 的全部修订。**v2.0 是破坏性版本**：来源（source）概念被删除，频道成为唯一的路由对象。

## 1. 频道即路由 `[FROZEN]`

一个频道同时拥有：

- 若干 **发送令牌**（`channel_tokens`）——发送身份与频道绑定；
- 若干 **送达目的地**（`channel_destinations`）——Bark / ntfy / Webhook；
- 一个 **Web Push 范围**（`push_enabled` + `push_scope` + `channel_push_devices`）。

消息创建请求不再决定路由。`POST /api/v1/messages` 的 Bearer key 是频道令牌，服务端由此推导 `channel` 与发送者标签。

## 2. 删除来源 `[FROZEN]`

- 删除 `/api/v1/sources*` 全部端点。
- 删除 `Source`、`CreatedSource`、`CreateSourceRequest`、`UpdateSourceRequest`、`SourceType`。
- `Message.source` 保留字段名，shape 变为 `{id, name}`：`id` 是 token id，`name` 是发送时快照的 token label。
- `GET /api/v1/messages` 删除 `source_id` 查询参数。
- 错误码删除 `invalid_source_id`，`POST /messages` 不再产生 `invalid_channel`。

## 3. 发送令牌 `[FROZEN]`

- 新端点：`GET/POST /channels/{id}/tokens`、`DELETE /channels/{id}/tokens/{token_id}`、`POST /channels/{id}/tokens/{token_id}/rotate`。
- 明文 key 只在创建/轮换响应中出现一次；服务端仅存 SHA-256。
- 一个频道可以有多个令牌（多发送端），令牌之间幂等键互相独立。
- `Idempotency-Key` 作用域从 source 改为 token。

### 兼容窗口

- 迁移会把每个旧 `api_keys.key_hash` 复制成 `channel_tokens`，旧 key 无需重签即可继续使用。
- 旧 source 绑定到其历史消息最多的频道；无消息的 source 绑定 `general`。
- `CreateMessageRequest.channel` 在 v2.0 仍被接受，但必须等于令牌的频道 slug，否则 `409 channel_conflict`。下一个版本删除该字段。

## 4. 送达目的地取代设备级配置 `[FROZEN]`

- 新端点：`GET/POST /channels/{id}/destinations`、`PATCH/DELETE /channels/{id}/destinations/{destination_id}`、`POST .../test`。
- 目的地类型只有 `bark` / `ntfy` / `webhook`，每条目的地一个 attempt，失败只重试该目的地。
- `config` 明文 JSON 存储；API 返回时敏感值（`device_key`/`bark_key`/`token`/`url`/`webhook_url`/`headers`）替换为 `"***"`。PATCH 时省略的键保持不变，`"***"` 视为未修改，`null` 删除该键。
- 删除 `devices.delivery_type`、`devices.delivery_config`；删除 `/devices/{id}/subscriptions`。

## 5. Web Push 范围 `[FROZEN]`

- `channels.push_enabled`：该频道是否扇出到 Web Push。
- `channels.push_scope`：`all`（所有启用设备）或 `selected`（仅 `channel_push_devices` 中的设备）。
- 设备新增全局 `min_priority`（默认 `low`）：低于阈值不发 Web Push。
- 删除 `device_channel_subscriptions` 与 `user_settings.push_enabled`；迁移时旧全局开关回填到各频道，旧每频道阈值统一回填 `low`（只多不少）。

## 6. 定向发送 `[FROZEN]`

- 删除 `CreateMessageRequest.devices` 与 `Message.target_devices`。
- 定向通过专用频道实现：一个只挂目标目的地、或 `push_scope=selected` 只选目标设备的频道。
- 消息不再携带任何路由决策。

## 7. 错误码变化

| 变化 | code |
|---|---|
| 删除 | `invalid_source_id`、`invalid_channel`（body channel 不再可选） |
| 新增 | `channel_conflict`（409，body channel 与 token 不一致） |
| 新增 | `invalid_destination_type`、`invalid_destination_config`（422） |

## 8. 迁移与回滚

- `000009_channel_routing`：建新表/列并回填。
- `000010_drop_legacy_routing`：删除旧表/列。
- 两个迁移的 down 都会主动抛错：**回滚只能恢复迁移前的数据库备份**。
- 迁移前必须 `pg_dump`；发布后执行 `messages.token_id IS NULL`、`source_label IS NULL` 计数应为 0。

## 9. 未修订事项

单用户模型、全局已读状态、全局 sequence（空洞合法）、软删除独立于归档、REST 权威 / WS 通知、CSRF 双提交、WS ticket 60s、事件保留期 410 全部继续有效。
