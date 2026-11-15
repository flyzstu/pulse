# Pulse API 调用手册（v2.0）

> 权威契约：`docs/contracts/openapi.yaml`。本手册是面向集成方的操作指南；契约与本文冲突时以契约为准。

## 目录

1. [认证模型](#一认证模型)
2. [频道、令牌与送达目的地](#二频道令牌与送达目的地)
3. [消息接口](#三消息接口)
4. [设备与 Web Push](#四设备与-web-push)
5. [实时 WebSocket 与事件流](#五实时-websocket-与事件流)
6. [快速集成实战](#六快速集成实战)
7. [错误码](#七错误码)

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
- `Idempotency-Key` 必填，8–128；同一 token 同 key 同 body → 返回原结果，不同 body → `409 idempotency_conflict`。
- 兼容期：`channel` 字段仍可传，但必须等于 token 的频道 slug，否则 `409 channel_conflict`。

响应 `201`，`data.source = { id, name }`（`name` 是 token label），`data.channel` 为频道 slug。

### 3.2 查询与状态

- `GET /api/v1/messages`：游标分页；参数 `limit` / `cursor` / `status` / `priority` / `channel` / `starred` / `q` / `created_after` / `created_before`。
- `GET /api/v1/messages/{id}`：单条。
- `PATCH /api/v1/messages/{id}`：`status` / `starred`；状态机 `unread↔read`、`→archived`、`archived→unread|read`。
- `DELETE /api/v1/messages/{id}`：软删除，与归档不同。

列表排序恒为 `created_at DESC, id DESC`；cursor 不透明，换筛选必须重置分页。

### 3.3 回复（v2.1）

- `POST /api/v1/messages/{id}/replies`：body 1–20000 字符。双轨认证：频道 Bearer token → `author_kind=agent`；session → `author_kind=user`（需 CSRF）。回复不扇出到任何目的地/推送，不进收件箱。
- `GET /api/v1/messages/{id}/replies`：`limit`(1–200，默认 50) + 不透明 `cursor`，按 `created_at ASC, id ASC`。
- `Message` 新增只读 `reply_count`；事件流新增 `message.replied`（aggregate=父消息）。
- Agent 回复会把 `read` 父消息翻回 `unread`；父消息软删除后回复级联删除、接口 404。
- 智能体对接完整指南见 [`AGENT-REPLY-PLUGIN.md`](AGENT-REPLY-PLUGIN.md)。

---

## 四、设备与 Web Push

设备只负责浏览器推送订阅，不再承载 Bark/ntfy/Webhook 配置。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/devices` | 设备列表（含 `min_priority`） |
| POST | `/devices/register` | 按 `installation_id` 幂等注册 |
| PATCH | `/devices/{id}` | `name` / `identifier` / `min_priority` |
| DELETE | `/devices/{id}` | 撤销并禁用其推送订阅 |
| POST | `/devices/{id}/test` | 仅测试 Web Push |
| GET | `/push/vapid-public-key` | 前端订阅所需的 VAPID 公钥 |
| POST | `/push/subscriptions` | 注册浏览器订阅 |
| DELETE | `/push/subscriptions/{id}` | 删除订阅 |

频道通过 `push_enabled` + `push_scope` 决定是否推送到设备：

- `all`：所有启用且未撤销的设备；
- `selected`：仅 `channel_push_devices` 中的设备；
- 设备级 `min_priority` 是全局阈值，低于阈值的消息不推送。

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
- `server.resumed.has_more=true` 时用 `GET /api/v1/events?after_sequence&through_sequence&limit` 续拉。
- `after_sequence` 早于保留期 → `410 cursor_expired` 或 `server.resync_required`，客户端做全量 REST 重同步。
- sequence 允许空洞；重复 event id 必须幂等。

### 5.3 事件类型

`message.created/updated/read/unread/starred/unstarred/archived/restored/deleted`、`message.replied`（v2.1，aggregate=父消息）、`device.updated`、`delivery.updated`。`source.*` 仅为历史回放保留，v2.0 不再产生。

---

## 六、快速集成实战

### 6.1 Shell / CI

```bash
curl -fsS -X POST "$PULSE_URL/api/v1/messages" \
  -H "Authorization: Bearer $PULSE_TOKEN" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d "{\"title\":\"Deploy finished\",\"body\":\"$GIT_SHA\",\"priority\":\"normal\"}"
```

### 6.2 Python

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

### 6.3 GitHub Actions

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

### 6.4 定向发送

不要按消息指定设备。需要只发某台设备时：

1. 新建频道（例如 `alerts-iphone`）；
2. `push_enabled=true`、`push_scope=selected`，只勾选目标设备；
3. 或只挂一个目标 Bark/ntfy/Webhook 目的地；
4. 给该频道单独生成 token，发送端按需选择 token。

---

## 七、错误码

| HTTP | code | 场景 |
|---|---|---|
| 400 | `csrf_failed` | CSRF/Origin 校验失败 |
| 400 | `invalid_request` | 请求体/参数格式非法 |
| 400 | `invalid_cursor` | cursor 非法 |
| 400 | `invalid_idempotency_key` | 缺失或长度不符 |
| 401 | `unauthorized` | 无/无效会话或令牌 |
| 404 | `not_found` | 资源不存在 |
| 409 | `channel_conflict` | body 的 channel 与 token 不一致 |
| 409 | `channel_in_use` | 频道仍被消息引用或为默认频道 |
| 409 | `idempotency_conflict` | 同 key 不同请求体 |
| 409 | `invalid_transition` | 消息状态非法转移 |
| 410 | `cursor_expired` | 事件回放超出保留期 |
| 422 | `validation_failed` | 请求校验失败 |
| 422 | `test_failed` | 目的地连通性测试失败 |
| 500 | `internal_error` | 服务端错误 |
| 503 | `not_ready` | 数据库不可用 |

响应封套：

```json
{ "error": { "code": "validation_failed", "message": "...", "request_id": "...", "details": [] } }
```
