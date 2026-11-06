# Pulse API 开发者文档 (v0.3.0)

> **Pulse** 是一个私有单用户通知中心与事件路由器。外部系统、脚本、Agent 与监控报警通过 REST API 接入，支持 Web Push (PWA)、iOS Bark（关键报警）、ntfy 以及自定义 Webhook 的多通道并发与定向投递。

---

## 目录

- [一、 服务架构与认证模型](#一-服务架构与认证模型)
  - [1.1 认证方式 A：Source API Key (消息生产)](#11-认证方式-a-source-api-key-消息生产)
  - [1.2 认证方式 B：Session + CSRF (管理端控制台)](#12-认证方式-b-session--csrf-管理端控制台)
  - [1.3 统一响应格式与错误码清单](#13-统一响应格式与错误码清单)
- [二、 核心消息接口 (Messages API)](#二-核心消息接口-messages-api)
  - [2.1 创建并发送消息 (POST /messages)](#21-创建并发送消息-post-messages)
  - [2.2 消息列表查询 (GET /messages)](#22-消息列表查询-get-messages)
  - [2.3 消息详情 (GET /messages/{id})](#23-消息详情-get-messagesid)
  - [2.4 更新消息状态 (PATCH /messages/{id})](#24-更新消息状态-patch-messagesid)
  - [2.5 删除消息 (DELETE /messages/{id})](#25-删除消息-delete-messagesid)
- [三、 接收端管理与订阅接口 (Targets & Devices API)](#三-接收端管理与订阅接口-targets--devices-api)
  - [3.1 设备列表 (GET /devices)](#31-设备列表-get-devices)
  - [3.2 设备注册 (POST /devices/register)](#32-设备注册-post-devicesregister)
  - [3.3 修改设备配置与通知渠道 (PATCH /devices/{id})](#33-修改设备配置与通知渠道-patch-devicesid)
  - [3.4 撤销设备 (DELETE /devices/{id})](#34-撤销设备-delete-devicesid)
  - [3.5 查询设备频道订阅 (GET /devices/{id}/subscriptions)](#35-查询设备频道订阅-get-devicesidsubscriptions)
  - [3.6 批量更新设备频道订阅 (PUT /devices/{id}/subscriptions)](#36-批量更新设备频道订阅-put-devicesidsubscriptions)
- [四、 外部推送通道管理 (Delivery Targets API)](#四-外部推送通道管理-delivery-targets-api)
  - [4.1 通道 CRUD 接口](#41-通道-crud-接口)
  - [4.2 通道一键连通性测试 (POST /delivery-targets/{id}/test)](#42-通道一键连通性测试-post-delivery-targetsidtest)
- [五、 频道管理接口 (Channels API)](#五-频道管理接口-channels-api)
- [六、 来源管理接口 (Sources API)](#六-来源管理接口-sources-api)
- [七、 实时 WebSocket 与事件流 (Events API)](#七-实时-websocket-与事件流-events-api)
- [八、 快速集成实战 (Cookbook)](#八-快速集成实战-cookbook)

---

## 一、 服务架构与认证模型

默认入口：`https://pulse.fly97.fun:8443/api/v1` (生产环境) 或 `http://localhost:8080/api/v1` (本地开发)。

### 1.1 认证方式 A：Source API Key (消息生产)
- **适用场景**：外部脚本、定时任务、监控服务、CI/CD 构建、自动化 Agent；
- **鉴权 Header**：`Authorization: Bearer <SOURCE_API_KEY>`
- **安全约定**：
  - 每个接入方应在「来源 (Sources)」中申请独立的 Source；
  - 密钥在创建或轮换时**仅明文展示一次**，服务端仅存储 SHA-256 哈希值；
  - 消息所属的来源直接绑定在 Key 上，**禁止且无需**在消息体中指定 source。

### 1.2 认证方式 B：Session + CSRF (管理端控制台)
- **适用场景**：Web 仪表盘、PWA 客户端管理设备、频道、设置等；
- **鉴权 Cookie**：`pulse_session=<SESSION_TOKEN>`
- **双提交 CSRF 防护**：对于所有写操作（POST / PATCH / DELETE / PUT），客户端必须从 `pulse_csrf` Cookie 提取值，并通过 HTTP Header `X-CSRF-Token: <CSRF_TOKEN>` 原样回传，且必须通过 Same-Origin 校验。

### 1.3 统一响应格式与错误码清单

#### 成功响应格式 (Envelope)
```json
{
  "data": { ... },
  "meta": { ... } // 分页场景下存在
}
```

#### 失败响应格式
```json
{
  "error": {
    "code": "invalid_device",
    "message": "No enabled target devices matched",
    "request_id": "147e2bd4-341e-47f3-9a01-3fadd676a580"
  }
}
```

#### 核心错误码表 (Stable Error Codes)
| HTTP 状态码 | code | 说明 |
|---|---|---|
| 400 | `invalid_request` | 请求 JSON 格式不合规或反序列化失败 |
| 400 | `csrf_failed` | CSRF Token 缺失、不一致或跨域拦截 |
| 400 | `invalid_idempotency_key`| `Idempotency-Key` 缺失或长度不在 8~128 之间 |
| 401 | `unauthorized` | 缺少有效 Token、Cookie 或 Source Key 无效 |
| 404 | `not_found` | 指定 ID 的资源不存在 |
| 409 | `conflict` | 频道 slug、设备 identifier 或来源名称冲突 |
| 409 | `idempotency_conflict` | 相同的 Idempotency-Key 提交了不同的请求内容 |
| 409 | `channel_in_use` | 频道仍被历史消息引用或为默认频道，禁止删除 |
| 422 | `validation_failed` | 业务参数校验失败（字符长度、枚举值非法等） |
| 422 | `invalid_channel` | 消息指定的 channel 不存在 |
| 422 | `invalid_device` | 指定的定向 devices 均不可达或已被禁用 |
| 422 | `test_failed` | 通道连通性测试失败（返回远端详细报错） |

---

## 二、 核心消息接口 (Messages API)

### 2.1 创建并发送消息 (POST /messages)

这是最核心的消息投递端点。

- **URL**: `POST /api/v1/messages`
- **认证**: `Authorization: Bearer <SOURCE_KEY>`
- **必填请求头**:
  - `Idempotency-Key`: 唯一幂等键（长度 8~128 位，建议使用 UUID v4）
  - `Content-Type`: `application/json`

#### 请求参数
| 字段 | 类型 | 必填 | 默认值 | 说明 |
|---|---|---|---|---|
| `title` | string | **是** | - | 消息标题（1~200 字符） |
| `body` | string | 否 | null | 消息正文（支持 Markdown，最大 20,000 字符） |
| `channel` | string | 否 | `"general"` | 频道标识 slug（1~64 字符，小写字母/数字/下划线/横杠） |
| `priority` | string | 否 | `"normal"` | 优先级：`low`、`normal`、`high`、`critical`（影响免打扰抑制与响铃方式） |
| `devices` | string[]| 否 | null | **[v0.2.0 新增] 定向设备列表**。填入设备的 `identifier`（如 `["iphone-main"]`）或 UUID。**不填则按频道订阅广播** |
| `dedup_key`| string | 否 | null | 去重键（最大 256 字符） |
| `payload` | object | 否 | `{}` | 任意自定义 JSON 扩展对象（Web 详情页可折叠展示并高亮） |

#### 路由决策规则
1. **定向设备模式 (Targeted Mode)**：
   若填入了 `devices: ["iphone-main"]`，系统**仅精准派发给该目标设备**，忽略其他设备的频道订阅状态，实现精确打击；
2. **频道广播模式 (Broadcast Mode)**：
   若未填 `devices`（或为空数组），系统根据该消息的 `channel`，自动查出**所有已订阅该频道的有效设备**，并依据每台设备设置的 `min_priority` 进行智能分发。

#### 请求示例 (定向发给主力手机)
```bash
curl -X POST https://pulse.fly97.fun:8443/api/v1/messages \
  -H "Authorization: Bearer psk_your_source_key_here" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "生产数据库连接池耗尽告警",
    "body": "当前活跃连接数达到 98%，请立即介入排查慢查询。",
    "channel": "alerts",
    "priority": "critical",
    "devices": ["iphone-main"],
    "payload": {
      "cluster": "k0s-prod",
      "pool_size": 100,
      "active": 98
    }
  }'
```

#### 成功响应 (`201 Created`)
```json
{
  "data": {
    "id": "3fba8986-1ee9-4412-bb9f-9fdeb94ce6ff",
    "title": "生产数据库连接池耗尽告警",
    "body": "当前活跃连接数达到 98%，请立即介入排查慢查询。",
    "source": {
      "id": "0e9c1d28-3a3b-4d43-a719-49cd3927b7c9",
      "name": "Kubernetes Watcher",
      "type": "system"
    },
    "channel": "alerts",
    "priority": "critical",
    "status": "unread",
    "starred": false,
    "dedup_key": null,
    "payload": { "cluster": "k0s-prod", "pool_size": 100, "active": 98 },
    "created_at": "2026-11-05T08:22:17.039276Z",
    "read_at": null,
    "archived_at": null,
    "target_devices": ["iphone-main"]
  }
}
```

#### 2.1.1 ntfy 高级特性与操作按钮 (ntfy 透传)
当你的接收端或外部通道包含 `ntfy` 时，除了系统默认映射的优先级与标签外，可以在 `POST /api/v1/messages` 的 `payload.ntfy` 节点中传入 ntfy 官方支持的所有高级特性：
- **`actions`**: 交互式操作按钮（如 `view` 打开网页、`http` 直接触发自动化接口、`broadcast` Android 广播）
- **`tags`**: 自定义 Emoji 标签（如 `["skull", "fire"]`）
- **`attach`**: 附件 / 图片 URL（在通知内直接预览大图）
- **`icon`**: 自定义通知图标 URL
- **`click`**: 自定义点击跳转 URL（若不填，Pulse 默认自动注入当前消息的收件箱详情链接）

**发送带 ntfy 快捷操作按钮的示例**：
```json
POST /api/v1/messages
{
  "title": "生产服务异常报警",
  "body": "检测到 CPU 持续 100%，请选择处理动作：",
  "channel": "alerts",
  "priority": "critical",
  "payload": {
    "ntfy": {
      "tags": ["skull", "warning"],
      "actions": [
        {
          "action": "http",
          "label": "一键重启 Pod",
          "url": "https://api.fly97.fun/restart-pod",
          "method": "POST"
        },
        {
          "action": "view",
          "label": "查看 Grafana 监控",
          "url": "https://grafana.fly97.fun"
        }
      ],
      "attach": "https://pulse.fly97.fun:8443/icons/icon-192.png"
    }
  }
}
```


#### 2.1.2 Bark 高级特性透传支持 (Sound, Call, Copy, Group, Icon, Badge)
当接收端为 `bark` 时，除了系统默认映射的参数与直达链接外，可以在 `POST /api/v1/messages` 的 `payload.bark` 节点中传入 Bark 官方支持的高级特性：
- **`sound`**: 自定义铃声名称（如 `alarm.caf`、`minuet.caf`、`chime.caf`、`glass.caf` 等）
- **`call`**: 持续大音量响铃 30 秒（传入 `"1"`）
- **`volume`**: 自定义音量（`0` 到 `10` 的整数）
- **`copy`**: 点击通知或自动复制到剪贴板的文本（如验证码）
- **`automaticallyCopy`**: 收到通知自动复制到剪贴板（传入 `"1"`）
- **`badge`**: 设置 App 角标未读数字（如 `1`）
- **`icon`**: 自定义通知左侧圆形图标 URL
- **`group`**: 自定义通知折叠分组名称
- **`isArchive`**: 是否保存到 Bark 本地历史记录（`"1"` 保存，`"0"` 不保存）
- **`url`**: 自定义点击跳转链接（若不填，Pulse 默认自动注入当前消息的收件箱详情链接）

**发送带 Bark 自动复制验证码与持续响铃的示例**：
```json
POST /api/v1/messages
{
  "title": "二要素验证码",
  "body": "您的登录验证码是 952700，5分钟内有效。",
  "channel": "general",
  "priority": "critical",
  "payload": {
    "bark": {
      "copy": "952700",
      "automaticallyCopy": "1",
      "sound": "alarm.caf",
      "call": "1",
      "group": "2FA",
      "badge": 1
    }
  }
}
```
---

### 2.2 消息列表查询 (GET /messages)

- **URL**: `GET /api/v1/messages`
- **认证**: Session Cookie
- **Query 参数**:
  - `status`: 状态筛选 (`unread` / `read` / `archived`，默认全部)
  - `channel`: 频道 slug 筛选
  - `source_id`: 来源 UUID 筛选
  - `priority`: 优先级筛选 (`low` / `normal` / `high` / `critical`)
  - `starred`: 布尔值筛选 (`true` / `false`)
  - `q`: 全文字符串检索（模糊匹配标题和正文）
  - `limit`: 分页拉取条数（1~100，默认 30）
  - `cursor`: 不透明分页游标（取自上一页响应的 `meta.next_cursor`）

#### 成功响应 (`200 OK`)
```json
{
  "data": [ ... ],
  "meta": {
    "has_more": true,
    "next_cursor": "eyJjcmVhdGVkX2F0IjoiMjAyNi0xMS0..."
  }
}
```

---

### 2.3 消息详情 (GET /messages/{id})
- **URL**: `GET /api/v1/messages/{message_id}`
- **认证**: Session Cookie
- **返回**: 完整消息对象。

### 2.4 更新消息状态 (PATCH /messages/{id})
- **URL**: `PATCH /api/v1/messages/{message_id}`
- **认证**: Session Cookie + CSRF
- **请求体**:
  ```json
  {
    "status": "read", // 状态转移: unread <-> read, unread|read <-> archived
    "starred": true   // 是否星标收藏
  }
  ```

### 2.5 删除消息 (DELETE /messages/{id})
- **URL**: `DELETE /api/v1/messages/{message_id}`
- **认证**: Session Cookie + CSRF
- **说明**: 软删除。成功返回 `204 No Content`。

---

## 三、 设备管理与订阅接口 (Devices API - v0.2.0 新增)

### 3.1 设备列表 (GET /devices)
- **URL**: `GET /api/v1/devices`
- **认证**: Session Cookie
- **响应体**:
```json
{
  "data": [
    {
      "id": "4fbbdbb9-70d8-4acb-9b32-30b6526c5199",
      "installation_id": "b4b9c933169c4eedb3468144ba13342c",
      "name": "我的主力 iPhone",
      "identifier": "iphone-main",
      "platform": "ios_pwa",
      "enabled": true,
      "delivery_type": "bark",
      "delivery_config": {
        "bark_key": "bX83kdf9A2bC3d"
      },
      "last_seen_at": "2026-11-05T08:22:15Z",
      "created_at": "2026-11-01T05:57:04Z"
    }
  ]
}
```

---

### 3.2 设备注册 (POST /devices/register)
- **URL**: `POST /api/v1/devices/register`
- **认证**: Session Cookie + CSRF
- **请求体**:
```json
{
  "installation_id": "b4b9c933169c4eedb3468144ba13342c", // 客户端生成的稳定唯一安装标识 (8~128字符)
  "name": "iPhone · swift-falcon", // 可选，留空或带默认字样时服务端自动分配趣味别名
  "platform": "ios_pwa",           // "web" | "ios_pwa" | "android_pwa" | "desktop_pwa" | "unknown"
  "user_agent": "Mozilla/5.0..."
}
```
- **特性**: 幂等注册。已存在设备不会覆盖其 `name` 和 `identifier`，新注册设备会自动完成现有频道的初始订阅。

---

### 3.3 修改设备配置与通知渠道 (PATCH /devices/{id})
支持给设备随时重命名、更换唯一 target identifier，以及绑定通知渠道参数。

- **URL**: `PATCH /api/v1/devices/{device_id}`
- **认证**: Session Cookie + CSRF
- **请求体**:
```json
{
  "name": "工位 Mac",
  "identifier": "work-mac",
  "delivery_type": "bark", // "webpush" | "bark" | "webhook" | "all"
  "delivery_config": {
    "bark_key": "bX83kdf9A2bC3d",
    "bark_server": "https://api.day.app" // 可选，自建 bark 填写私有域名
  }
}
```

---

### 3.4 撤销设备 (DELETE /devices/{id})
- **URL**: `DELETE /api/v1/devices/{device_id}`
- **说明**: 禁用设备并级联使关联的 Web Push 订阅失效。成功返回 `204 No Content`。

---

### 3.5 查询设备频道订阅 (GET /devices/{id}/subscriptions)
- **URL**: `GET /api/v1/devices/{device_id}/subscriptions`
- **响应体**:
```json
{
  "data": [
    {
      "channel_id": "b3c36e51-4785-45fa-be0a-610184554e7c",
      "channel_slug": "general",
      "channel_name": "General",
      "enabled": true,
      "min_priority": "critical" // low, normal, high, critical
    },
    {
      "channel_id": "606350e8-76ea-48a2-bef5-514afe743651",
      "channel_slug": "deploy-e2e",
      "channel_name": "deploy-e2e",
      "enabled": false,
      "min_priority": "low"
    }
  ]
}
```

---

### 3.6 批量更新设备频道订阅 (PUT /devices/{id}/subscriptions)
自由决定设备接收哪些频道的通知，以及设定的最低过滤优先级。

- **URL**: `PUT /api/v1/devices/{device_id}/subscriptions`
- **请求体**:
```json
{
  "subscriptions": [
    {
      "channel_slug": "general",
      "enabled": true,
      "min_priority": "critical"
    },
    {
      "channel_slug": "deploy-e2e",
      "enabled": false
    }
  ]
}
```

---

## 四、 外部推送通道管理 (Delivery Targets API)

除了绑定在设备上的通知外，Pulse 支持设置公共的外部报警接收端（如 Bark 全局通道、ntfy Topic 广播或团队 Webhook）。

### 4.1 通道 CRUD 接口
- `GET /api/v1/delivery-targets`: 获取已配置通道列表
- `POST /api/v1/delivery-targets`: 创建通道
- `PATCH /api/v1/delivery-targets/{id}`: 编辑通道（支持热切换 `type`）
- `DELETE /api/v1/delivery-targets/{id}`: 删除通道

#### 创建 ntfy 通道请求体示例：
```json
{
  "name": "ntfy 运维警报",
  "type": "ntfy",
  "enabled": true,
  "config": {
    "server": "https://ntfy.sh",
    "topic": "my-company-alerts",
    "token": "tk_optional_auth_token"
  },
  "priorities": ["high", "critical"],
  "channel_slugs": ["alerts", "infra"] // 为空则匹配全部频道
}
```

### 4.2 通道一键连通性测试 (POST /delivery-targets/{id}/test)
- **URL**: `POST /api/v1/delivery-targets/{target_id}/test`
- **说明**: 触发一次实时测试投递，直接返回远端服务器的校验结果。
- **成功响应**: `{ "data": { "success": true, "message": "Test notification delivered successfully" } }`
- **失败响应 (`422`)**: 返回远端具体的拒绝原因（如 Bark 返回的 `device token not found`）。

---

## 五、 频道管理接口 (Channels API)

- `GET /api/v1/channels`: 获取频道列表
- `POST /api/v1/channels`: 新增频道
  ```json
  { "slug": "finance", "name": "财务账单", "description": "扣费与续费提醒" }
  ```
- `PATCH /api/v1/channels/{id}`: 修改频道名称或描述
- `DELETE /api/v1/channels/{id}`: 删除频道（若仍有消息引用或为 `general` 默认频道，将返回 `409 channel_in_use`）

---

## 六、 来源管理接口 (Sources API)

- `GET /api/v1/sources`: 来源列表（包含关联的活跃 API Key 前缀）
- `POST /api/v1/sources`: 创建来源（响应中下发一次性明文 `api_key`）
- `PATCH /api/v1/sources/{id}`: 修改名称、描述或启停状态 (`enabled: false`)
- `POST /api/v1/sources/{id}/rotate-key`: **轮换密钥**（旧 Key 立即失效，下发新的明文 `api_key`）
- `DELETE /api/v1/sources/{id}`: 软删除来源

---

## 七、 实时 WebSocket 与事件流 (Events API)

### 7.1 WebSocket 连接握手
1. **获取一次性 Ticket**:
   ```bash
   POST /api/v1/ws-ticket (带 Session Cookie)
   # 返回: { "data": { "ticket": "<TICKET_STRING>" } }
   ```
2. **建立 WebSocket 连接**:
   `GET wss://pulse.fly97.fun:8443/api/v1/ws?ticket=<TICKET_STRING>`
3. **断线恢复与心跳**:
   - 客户端连接后发送 `client.resume`:
     ```json
     { "type": "client.resume", "after_sequence": 1024 }
     ```
   - 服务端首先补发历史事件，完成后发送 `server.resumed`，随后切换至实时事件推送；
   - 客户端周期性发送 `client.ping`，服务端回执 `server.pong`。

---

## 八、 快速集成实战 (Cookbook)

### 8.1 Python 集成模板
```python
import uuid
import requests

PULSE_URL = "https://pulse.fly97.fun:8443/api/v1/messages"
PULSE_KEY = "psk_xxxxxxxxxxxxxxxx"

def send_pulse_notification(title, body, channel="general", priority="normal", devices=None):
    headers = {
        "Authorization": f"Bearer {PULSE_KEY}",
        "Idempotency-Key": str(uuid.uuid4()),
        "Content-Type": "application/json",
    }
    payload = {
        "title": title,
        "body": body,
        "channel": channel,
        "priority": priority,
    }
    if devices:
        payload["devices"] = devices

    resp = requests.post(PULSE_URL, json=payload, headers=headers, timeout=10)
    resp.raise_for_status()
    return resp.json()["data"]

# 示例 1: 广播日常通知到 "glados" 频道 (只有订阅了该频道的设备会收到)
send_pulse_notification("GLaDOS 签到结果", "今日签到成功，剩余点数: 120", channel="glados")

# 示例 2: 定向叫醒指定主力手机
send_pulse_notification("磁盘空间严重告警", "根目录使用率超过 95%！", channel="alerts", priority="critical", devices=["iphone-main"])
```

### 8.2 Shell / cURL 一行流
```bash
curl -s -X POST https://pulse.fly97.fun:8443/api/v1/messages \
  -H "Authorization: Bearer $PULSE_TOKEN" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{"title":"备份完成","body":"全量备份耗时 42 秒","channel":"system"}'
```

### 8.3 GitHub Actions 工作流通知模板
```yaml
- name: Push to Pulse on Failure
  if: failure()
  run: |
    curl -s -X POST https://pulse.fly97.fun:8443/api/v1/messages \
      -H "Authorization: Bearer ${{ secrets.PULSE_TOKEN }}" \
      -H "Idempotency-Key: ${{ github.run_id }}-${{ github.run_attempt }}" \
      -H "Content-Type: application/json" \
      -d '{
        "title": "CI/CD 构建失败",
        "body": "分支: ${{ github.ref_name }} | 提交: ${{ github.sha }}\n工作流: ${{ github.workflow }}",
        "channel": "deploys",
        "priority": "high"
      }'
```
