# Pulse API 调用手册（v2.1）

> 权威契约：`docs/contracts/openapi.yaml`。本手册是面向集成方的操作指南；契约与本文冲突时以契约为准。

## 目录

1. [认证模型](#一认证模型)
2. [频道、令牌与送达目的地](#二频道令牌与送达目的地)
3. [消息接口](#三消息接口)
4. [设备与 Web Push](#四设备与-web-push)
5. [实时 WebSocket 与事件流](#五实时-websocket-与事件流)
6. [仪表盘辅助端点](#六仪表盘辅助端点)
7. [快速集成实战](#七快速集成实战)
8. [错误码](#八错误码)

---

## 一、认证模型

Pulse 是单用户系统，有两条完全隔离的认证轨道：

| 轨道 | 凭据 | 用途 |
|---|---|---|
| 仪表盘 | HttpOnly `pulse_session` cookie + 双提交 CSRF | 浏览器管理频道、令牌、目的地、设备 |
| 消息摄入 | `Authorization: Bearer <channel token>` | 外部集成发送消息 |

- **令牌决定频道**：token 在创建时绑定频道，`POST /api/v1/messages` 不再接受路由参数。
- 令牌明文只在创建/轮换时返回一次，服务端仅存 SHA-256。
- 仪表盘变更请求必须带 `X-CSRF-Token`，值等于 `pulse_csrf` cookie；缺失/不匹配 → `400 csrf_failed`。
- 仪表盘登录使用 Authelia OIDC（授权码 + PKCE + state/nonce）：`/api/v1/auth/login` → Authelia → `/api/v1/auth/callback` → 下发 `pulse_session` + `pulse_csrf`；`/api/v1/auth/logout` 撤销本地会话并触发 RP-Initiated Logout。
- `PULSE_SESSION_TOKEN` 仅用于 OIDC 未启用时的开发/break-glass；OIDC 启用时忽略。

---

## 二、频道、令牌与送达目的地

### 2.1 创建频道（一次配完）

`POST /api/v1/channels` 支持在同一个事务里创建频道、目的地和发送令牌：

```json
{
  "slug": "alerts",
  "name": "告警",
  "description": "生产环境告警",
  "push_enabled": true,
  "push_scope": "selected",
  "push_device_ids": ["<device-uuid>"],
  "destinations": [
    { "name": "iPhone Bark", "type": "bark", "config": { "device_key": "..." }, "min_priority": "high" },
    { "name": "运维 ntfy", "type": "ntfy", "config": { "server": "https://ntfy.sh", "topic": "ops" } }
  ],
  "issue_token": { "label": "dsh-dispatcher" }
}
```

响应：

```json
{
  "data": {
    "channel": { "id": "...", "slug": "alerts", "push_enabled": true, "push_scope": "selected" },
    "destinations": [ { "id": "...", "type": "bark", "config": { "device_key": "***" } } ],
    "token": { "id": "...", "label": "dsh-dispatcher", "key": "pch_xxx", "key_prefix": "pch_xxx" }
  }
}
```

`token.key` 只出现这一次。

### 2.2 频道详情与更新

- `GET /api/v1/channels`：列表（含 `token_count` / `destination_count` / `push_scope`）。
- `GET /api/v1/channels/{id}`：频道 + destinations。
- `PATCH /api/v1/channels/{id}`：`name` / `description` / `push_enabled` / `push_scope` / `push_device_ids`。
- `DELETE /api/v1/channels/{id}`：有活跃消息时 409；删除后 tokens/destinations/push 关系级联删除。

### 2.3 发送令牌

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/channels/{id}/tokens` | 列表（不含明文） |
| POST | `/channels/{id}/tokens` | 新建，body 可带 `label`；返回一次性明文 |
| DELETE | `/channels/{id}/tokens/{token_id}` | 吊销，立即 401 |
| POST | `/channels/{id}/tokens/{token_id}/rotate` | 轮换，旧 key 立即失效 |

一个频道可以有多个令牌，用于区分不同发送端；幂等键按令牌隔离。

### 2.4 送达目的地

支持 `bark` / `ntfy` / `webhook`：

```json
{ "name": "iPhone", "type": "bark", "config": { "device_key": "..." }, "min_priority": "low" }
```

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/channels/{id}/destinations` | 列表（敏感值已打码） |
| POST | `/channels/{id}/destinations` | 新增，body 同上；返回 `201` |
| PATCH | `/channels/{id}/destinations/{destination_id}` | 更新，合并语义见下 |
| DELETE | `/channels/{id}/destinations/{destination_id}` | 删除，`204` |
| POST | `/channels/{id}/destinations/{destination_id}/test` | 发送测试通知 |

- `config` 明文存储，但 API 返回时敏感值替换为 `"***"`：
  - bark：`device_key` / `bark_key`
  - ntfy：`token`
  - webhook：`url` / `webhook_url` / `headers.*`
- `PATCH` 采用合并语义：省略键保持不变，`"***"` 视为未修改，`null` 删除该键。
- `POST /channels/{id}/destinations/{destination_id}/test` 发送一条测试通知，失败返回 `422 test_failed` 与远端原因。
- `min_priority`：低于该优先级的消息不会创建该目的地的投递任务。

---

## 三、消息接口

### 3.1 发送消息

```bash
curl -X POST https://pulse.example.com/api/v1/messages \
  -H "Authorization: Bearer pch_xxx" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "备份完成",
    "body": "全量备份完成，共耗时 42 秒。",
    "priority": "normal",
    "payload": { "job": "backup", "seconds": 42 }
  }'
```

- `title` 必填，1–200。
- `body` ≤ 20000。
- `priority`：`low` / `normal` / `high` / `critical`，默认 `normal`。
- `payload`：任意 JSON object，原样保存。
- `dedup_key`：可选，≤256 字符。服务端仅存储并原样返回（用于客户端/下游做关联与去重标记），**服务端不做去重**；同一消息的重复投递防护靠 `Idempotency-Key`。
- `Idempotency-Key` 必填，8–128；同一 token 同 key 同 body → 返回原结果，不同 body → `409 idempotency_conflict`。
- 兼容期：`channel` 字段仍可传，但必须等于 token 的频道 slug，否则 `409 channel_conflict`。

响应 `201`，`data.source = { id, name }`（`name` 是 token label），`data.channel` 为频道 slug。

### 3.2 查询与状态

- `GET /api/v1/messages`：游标分页；参数 `limit`（1–100，默认 30）/ `cursor` / `status` / `priority` / `channel` / `starred` / `q` / `created_after` / `created_before`。出现未知参数 → `400 invalid_query`。
- `GET /api/v1/messages/{id}`：单条。
- `PATCH /api/v1/messages/{id}`：`status` / `starred`；状态机 `unread↔read`、`→archived`、`archived→unread|read`。
- `DELETE /api/v1/messages/{id}`：软删除，与归档不同。

列表排序恒为 `created_at DESC, id DESC`；cursor 不透明，换筛选必须重置分页。

### 3.3 回复（v2.1）

- `POST /api/v1/messages/{id}/replies`：body 必填，1–20000 字符（请求体只有 `body` 一个字段）。双轨认证：频道 Bearer token → `author_kind=agent`；session → `author_kind=user`（需 CSRF）。Bearer 优先：同时带有效 token 和 session 时按 agent 处理。
- 回复不扇出到任何目的地/推送，不进收件箱。
- 响应 `201`，`data` 为 Reply 对象：`{ id, message_id, author_kind, author_label, body, created_at }`。`author_label` 由服务端取：agent = token label 快照，user = 固定 `"you"`，请求不可指定。
- `GET /api/v1/messages/{id}/replies`：`limit`(1–200，默认 50) + 不透明 `cursor`，按 `created_at ASC, id ASC`。
- `Message` 新增只读 `reply_count`；事件流新增 `message.replied`（aggregate=父消息）。
- Agent 回复会把 `read` 父消息翻回 `unread`（`read_at` 清空）；`archived` 父消息保持归档状态不变。父消息软删除后回复级联删除、接口 404。
- 智能体对接完整指南见 [`AGENT-REPLY-PLUGIN.md`](AGENT-REPLY-PLUGIN.md)。

---

## 四、设备与 Web Push

设备本体承载浏览器推送订阅与（可选的）FCM 注册令牌，不承载 Bark/ntfy/Webhook 配置。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/devices` | 设备列表（含 `min_priority`、`fcm_enabled`；不回显令牌） |
| POST | `/devices/register`、`POST /devices` | 按 `installation_id` 幂等注册；可携带 `fcm_token` 注册或轮换 FCM 令牌 |
| PATCH | `/devices/{id}` | `name` / `identifier` / `min_priority` |
| DELETE | `/devices/{id}` | 撤销并禁用其推送订阅 |
| DELETE | `/devices/{id}/fcm` | 清除 FCM 注册令牌（退出登录/卸载时调用），设备保留 |
| POST | `/devices/{id}/test` | 仅测试 Web Push |
| GET | `/push/vapid-public-key` | 前端订阅所需的 VAPID 公钥 |
| POST | `/push/subscriptions` | 注册浏览器订阅 |
| DELETE | `/push/subscriptions/{id}` | 删除订阅 |

频道通过 `push_enabled` + `push_scope` 决定是否推送到设备：

- `all`：所有启用且未撤销的设备；
- `selected`：仅 `channel_push_devices` 中的设备；
- 设备级 `min_priority` 是全局阈值，低于阈值的消息不推送。

### FCM 推送（可选，HTTP v1）

设备注册接口可携带 `fcm_token`（10–4096 可打印 ASCII）：

- **注册/轮换**：同一 `installation_id` 再次上报 `fcm_token` 即轮换——替换旧令牌并清除 `fcm_disabled_at` 恢复投递；
- **注销**：`DELETE /devices/{id}/fcm` 清空令牌，投递立即停止；
- 两条接口都走仪表盘会话认证 + 双提交 CSRF；响应只含 `fcm_enabled`，**不回显令牌**；
- 服务端配置 `PULSE_FCM_PROJECT_ID` + `PULSE_FCM_CREDENTIALS_FILE` 后，消息按频道作用域扇出到设备（`delivery_attempts.device_id`），由 worker 以标准 OAuth2 服务账号（JWT bearer）调用 FCM v1 投递**数据消息**（Android 客户端负责通知渲染与点击跳转）；
- 失效处理沿用 worker：`UNREGISTERED` / `SENDER_ID_MISMATCH` / HTTP 410 / “registration token is not valid” 视为令牌失效——**按本次投递实际所用令牌比对**后清空 `fcm_token`、置 `fcm_disabled_at`（期间已轮换的新令牌不受影响），不重试；`THIRD_PARTY_AUTH_ERROR` 等配置/凭据错误与 5xx 按指数退避重试、**绝不清令牌**，累计 10 次后终态 `failed`；设备被禁用/撤销或令牌注销后遗留的 pending 投递会在下一轮领取后立即终态，不会永久滞留；
- **未联调限制**：投递与令牌失效链路由本地 `httptest` 模拟（OAuth2 token 端点 + FCM v1 端点）覆盖，并在临时本地 PostgreSQL 上执行真实迁移与集成测试（注册/轮换/解绑、入队与 worker 领取、Web Push 回归），**未与真实 Firebase 项目联调、不发送真实通知**；启用前请先用测试设备验证端到端链路。

---

## 五、实时 WebSocket 与事件流

### 5.1 连接

1. `POST /api/v1/ws-ticket` 获取一次性 ticket（TTL 60s）。
2. 连接 `GET /api/v1/ws?ticket=<ticket>`。
3. 帧顺序：`server.connected → client.resume → server.resumed → 实时事件`。
4. 心跳按 `server.connected.heartbeat_interval_seconds` 发送 `client.ping`。

### 5.2 回放

```json
{ "type": "client.resume", "request_id": "...", "data": { "after_sequence": 123 } }
```

- 服务端捕获高水位 H，回放 `(after, H]`，再切换实时。
- `server.resumed.has_more=true` 时用 `GET /api/v1/events?after_sequence&through_sequence&limit` 续拉（`after_sequence` 必填；`limit` 1–500，默认 200）。
- `after_sequence` 早于保留期 → `410 cursor_expired` 或 `server.resync_required`，客户端做全量 REST 重同步。
- sequence 允许空洞；重复 event id 必须幂等。

### 5.3 事件类型

`message.created/updated/read/unread/starred/unstarred/archived/restored/deleted`、`message.replied`（v2.1，aggregate=父消息）、`device.updated`、`delivery.updated`。`source.*` 仅为历史回放保留，v2.0 不再产生。

---

## 六、仪表盘辅助端点

以下端点走仪表盘会话 cookie（+ 变更请求带 `X-CSRF-Token`），供 Web/PWA 使用；外部集成一般用不到。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/session` | 当前会话状态：`{ authenticated, mode: "single" }` |
| DELETE | `/session` | 登出，撤销本地会话（`204`） |
| GET | `/stats` | 收件箱计数：`unread` / `total` / `archived` / `critical_unread` |
| GET | `/settings` | 用户级设置 |
| PATCH | `/settings` | 更新设置，body 至少一个字段 |

`settings` 字段：

```json
{
  "theme": "system",            // system | light | dark
  "default_channel": "general", // ≤64 字符
  "push_enabled": true,
  "quiet_hours": {              // 可null
    "enabled": true,
    "start": "23:00",           // HH:MM
    "end": "07:00",
    "timezone": "Asia/Shanghai"
  }
}
```

---

## 七、快速集成实战

### 7.1 Shell / CI

```bash
curl -fsS -X POST "$PULSE_URL/api/v1/messages" \
  -H "Authorization: Bearer $PULSE_TOKEN" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d "{\"title\":\"Deploy finished\",\"body\":\"$GIT_SHA\",\"priority\":\"normal\"}"
```

### 7.2 Python

```python
import os, uuid, requests

requests.post(
    f"{os.environ['PULSE_URL']}/api/v1/messages",
    headers={
        "Authorization": f"Bearer {os.environ['PULSE_TOKEN']}",
        "Idempotency-Key": str(uuid.uuid4()),
    },
    json={"title": "Backup finished", "body": "42s", "priority": "normal"},
    timeout=5,
).raise_for_status()
```

### 7.3 GitHub Actions

```yaml
- name: Notify Pulse
  env:
    PULSE_URL: ${{ secrets.PULSE_URL }}
    PULSE_TOKEN: ${{ secrets.PULSE_TOKEN }}
  run: |
    curl -fsS -X POST "$PULSE_URL/api/v1/messages" \
      -H "Authorization: Bearer $PULSE_TOKEN" \
      -H "Idempotency-Key: ${{ github.run_id }}-${{ github.job }}" \
      -H "Content-Type: application/json" \
      -d "{\"title\":\"Workflow ${{ github.workflow }} finished\",\"body\":\"${{ github.sha }}\",\"priority\":\"normal\"}"
```

### 7.4 定向发送

不要按消息指定设备。需要只发某台设备时：

1. 新建频道（例如 `alerts-iphone`）；
2. `push_enabled=true`、`push_scope=selected`，只勾选目标设备；
3. 或只挂一个目标 Bark/ntfy/Webhook 目的地；
4. 给该频道单独生成 token，发送端按需选择 token。

---

## 八、错误码

| HTTP | code | 场景 |
|---|---|---|
| 400 | `csrf_failed` | CSRF/Origin 校验失败 |
| 400 | `invalid_request` | 请求体格式非法（兜底） |
| 400 | `invalid_cursor` | cursor 非法、过长或与请求筛选不匹配 |
| 400 | `invalid_idempotency_key` | 缺失或长度不符（8–128） |
| 400 | `invalid_limit` | `limit` 越界（消息 1–100 / 回复 1–200 / 事件 1–500） |
| 400 | `invalid_query` | 列表出现未知查询参数 |
| 400 | `invalid_filter` | `channel` / `q` 超过契约长度限制 |
| 400 | `invalid_status` | 列表 `status` 过滤值非法（PATCH 状态非法时为 422，见下） |
| 400 | `invalid_priority` | `priority` 值非法 |
| 400 | `invalid_starred` | `starred` 不是布尔值 |
| 400 | `invalid_created_after` / `invalid_created_before` | 时间过滤参数格式非法 |
| 400 | `invalid_sequence` | `after_sequence` 缺失/非法、`through_sequence` 小于 `after_sequence`、或请求序列高于当前高水位 |
| 400 | `invalid_id` | 路径参数不是 UUID |
| 401 | `unauthorized` | 无/无效会话或令牌 |
| 404 | `not_found` | 资源不存在 |
| 409 | `channel_conflict` | body 的 channel 与 token 不一致 |
| 409 | `channel_in_use` | 频道仍被消息引用或为默认频道 |
| 409 | `idempotency_conflict` | 同 key 不同请求体 |
| 409 | `invalid_transition` | 消息状态非法转移 |
| 410 | `cursor_expired` | 事件回放超出保留期 |
| 422 | `validation_failed` | 请求校验失败（兜底） |
| 422 | `invalid_status` | PATCH 消息状态值非法 |
| 422 | `test_failed` | 目的地连通性测试失败 |
| 422 | `invalid_endpoint` | Push endpoint 未通过 SSRF 校验 |
| 422 | `invalid_device` | 设备不存在或订阅无法存储 |
| 500 | `internal_error` | 服务端错误 |
| 503 | `not_ready` | 数据库不可用 |

WebSocket 层另有帧级错误（非 HTTP 状态码）：帧不符合协议或 `client.ping` 带 data 时，服务端下发 `error` 帧，`code` 为 `invalid_frame`。

响应封套：

```json
{ "error": { "code": "validation_failed", "message": "...", "request_id": "...", "details": [] } }
```
