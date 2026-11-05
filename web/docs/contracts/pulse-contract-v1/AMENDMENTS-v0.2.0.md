# Pulse API Contract — v0.2.0 Amendments

本文件定义 Pulse v0.2.0 大版本升级的契约修订与新增特性。

## 核心设计：设备唯一标识、频道订阅与定向消息路由

### 1. 设备全局唯一标识与别名机制 (Device Identifier) `[FROZEN]`
- 每个设备拥有系统生成的 `id` (UUID) 与全局唯一的人类可读标识 `identifier`（正则 `^[a-z0-9][a-z0-9_-]{0,63}$`）。
- **自动分配**：新设备首次调用 `POST /api/v1/devices/register` 时，若未提供 `identifier`，服务端自动分配「平台 + 趣味词组」（例如 `iphone-swift-falcon`、`desktop-calm-harbor`），并设置友好的默认名称 `iPhone · swift-falcon`。
- **防覆盖保护**：后续会话刷新调用 `POST /api/v1/devices/register` 时，仅刷新 `last_seen_at` 与 `user_agent`，**禁止**覆盖用户自定义的 `name` 和 `identifier`。
- **重命名与配置更新**：新增 `PATCH /api/v1/devices/{device_id}`，支持修改 `name`、`identifier`、`delivery_type` 与 `delivery_config`。

### 2. 设备订阅频道 (Device Channel Subscriptions) `[FROZEN]`
- 设备与频道的订阅关系由 `device_channel_subscriptions` 维护，联合唯一键 `(device_id, channel_id)`。
- API：
  - `GET /api/v1/devices/{device_id}/subscriptions`：查看指定设备对全部频道的订阅状态及最低触发优先级 `min_priority`。
  - `PUT /api/v1/devices/{device_id}/subscriptions`：批量更新该设备的频道订阅设置。
- 默认行为：新注册设备默认全量订阅系统现有所有频道，`min_priority` 默认 `low`。

### 3. 定向设备消息投递 (Targeted Device Ingestion) `[FROZEN]`
- `POST /api/v1/messages` 请求体新增可选字段 `devices: string[]`（支持设备 `identifier` 或 `UUID`）。
- **路由决策规则**：
  1. 若显式指定了 `devices`（且非空）：
     - 投递目标集合仅包含指定的设备；
  2. 若未指定 `devices`（或为空）：
     - 投递目标集合为**所有订阅了当前消息所在频道的有效设备**（且消息优先级满足订阅的 `min_priority`）。

### 4. 设备级个性化通知渠道 (Device Delivery Providers) `[FROZEN]`
- 设备支持配置自身的通知投递渠道：
  - `delivery_type`：`webpush`（默认）、`bark`、`webhook`、`all`。
  - `delivery_config`：存放专属渠道参数（如 Bark Key、私有服务器地址、Webhook 目标 URL 等）。
- 消息派发时，Worker 根据每台目标设备自选的 `delivery_type` 与 `delivery_config`，向该设备绑定的端点发起精准呼叫。
