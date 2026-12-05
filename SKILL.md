---
name: pulse-notify
description: >-
  Send notifications and alerts to a Pulse server (contract v2.1) or reply to
  existing Pulse message threads using a channel Bearer token. Use whenever an
  AI agent, script, CI job, or automation needs to push a message to Pulse,
  notify the user via Pulse, or post/read replies in a Pulse message thread.
---

# Pulse 消息接入与发送指南（AI Agent Skill）

Pulse 是个人通知中心（契约 v2.1）。外部脚本与 AI Agent 通过**频道发送令牌（Channel Token）**向 Pulse 发送消息或回复消息线程；频道路由、Web Push 设备范围以及 Bark / ntfy / Webhook 扇出全部由服务端按令牌绑定的频道自动完成。

---

## 1. 前置配置（环境变量）

调用前从环境变量读取配置，**严禁在代码、命令回显或日志中硬编码/打印令牌明文**：

| 变量 | 说明 | 示例 |
|---|---|---|
| `PULSE_URL` | Pulse 服务根地址（末尾不加 `/`） | `https://pulse.fly97.fun:8443` |
| `PULSE_TOKEN` | 频道发送令牌（在 Web 控制台「频道 → 管理 → 发送令牌」创建，仅展示一次） | `pch_...` |

> **关键原则：令牌决定频道**。消息会自动进入该令牌绑定的频道，请求体**无需**传 `channel`（也不支持指定 `devices`）。如需定向发送或静音，请在 Pulse 控制台使用对应的专用频道令牌。

---

## 2. 发送消息（`POST /api/v1/messages`）

### 必填请求头

- `Authorization: Bearer <PULSE_TOKEN>`
- `Idempotency-Key: <8–128 字符唯一键>`（**必填**，推荐 UUID；网络重试同一条消息时**必须复用同一个 key**）
- `Content-Type: application/json`

### 请求体字段

| 字段 | 必填 | 类型 | 约束与说明 |
|---|:---:|---|---|
| `title` | **是** | string | 1–200 字符，通知标题，简明扼要 |
| `body` | 否 | string | ≤ 20,000 字符，支持 Markdown（Web 端渲染，推送端自动转纯文本摘要） |
| `priority` | 否 | string | `low` \| `normal`（默认）\| `high` \| `critical` |
| `payload` | 否 | object | 任意 JSON 对象，原样存储并在详情页结构化展示 |
| `dedup_key` | 否 | string | ≤ 256 字符，仅存储并原样返回供下游关联（**服务端不做去重**，防重复投递靠 `Idempotency-Key`） |

> **严格校验**：请求体不允许出现契约外的未知字段（例如已废弃的 `devices`），否则返回 `400 invalid_request`。兼容期若传 `channel`，必须与令牌所属频道 slug 完全一致，否则返回 `409 channel_conflict`。

### 优先级选择建议

- `low`：常规状态同步、定时巡检正常结果
- `normal`：普通任务完成、构建成功、日常通知（默认）
- `high`：需要尽快关注的问题、构建/任务失败、异常波动
- `critical`：**仅用于真正紧急的故障/告警**（可能触发 iOS Bark Critical Alert 强提醒或突破勿扰）

### 调用示例

#### Shell (`curl`)

```bash
IDEM_KEY="$(uuidgen 2>/dev/null || python3 -c 'import uuid; print(uuid.uuid4())')"

curl -fsS -X POST "${PULSE_URL}/api/v1/messages" \
  -H "Authorization: Bearer ${PULSE_TOKEN}" \
  -H "Idempotency-Key: ${IDEM_KEY}" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "部署完成：pulse v0.5.0",
    "body": "镜像构建并滚动更新成功，健康检查返回 `v0.5.0`。",
    "priority": "normal",
    "payload": { "service": "pulse", "version": "v0.5.0" }
  }'
```

#### Python（仅用标准库，零依赖）

```python
import json
import os
import urllib.request
import uuid

def send_pulse(title: str, body: str = "", priority: str = "normal", payload: dict | None = None) -> dict:
    url = f"{os.environ['PULSE_URL'].rstrip('/')}/api/v1/messages"
    data = {"title": title, "body": body, "priority": priority}
    if payload is not None:
        data["payload"] = payload

    req = urllib.request.Request(
        url,
        data=json.dumps(data).encode("utf-8"),
        method="POST",
        headers={
            "Authorization": f"Bearer {os.environ['PULSE_TOKEN']}",
            "Idempotency-Key": str(uuid.uuid4()),
            "Content-Type": "application/json",
        },
    )
    with urllib.request.urlopen(req, timeout=10) as resp:
        return json.loads(resp.read().decode("utf-8"))["data"]
```

#### Node.js（原生 `fetch`）

```js
import crypto from "node:crypto";

export async function sendPulse({ title, body = "", priority = "normal", payload }) {
  const res = await fetch(`${process.env.PULSE_URL.replace(/\/$/, "")}/api/v1/messages`, {
    method: "POST",
    headers: {
      Authorization: `Bearer ${process.env.PULSE_TOKEN}`,
      "Idempotency-Key": crypto.randomUUID(),
      "Content-Type": "application/json",
    },
    body: JSON.stringify({ title, body, priority, ...(payload ? { payload } : {}) }),
  });
  if (!res.ok) throw new Error(`Pulse HTTP ${res.status}: ${await res.text()}`);
  return (await res.json()).data;
}
```

成功返回 HTTP `201`，响应结构为 `{"data": {"id": "<message-uuid>", "channel": "<slug>", "source": {"id": "...", "name": "<token-label>"}, ...}}`。保存 `data.id` 即可用于后续线程回复。

---

## 3. 回复消息线程（v2.1，双向 Agent 对话）

当 Agent 通过 Webhook 收到 `message.created`（内含 `message.id`）或持有自己发出的 `message_id` 时，可用**同一个频道令牌**向该消息追加回复，或读取用户在该线程中的回复。

### 发表回复（`POST /api/v1/messages/{message_id}/replies`）

```bash
curl -fsS -X POST "${PULSE_URL}/api/v1/messages/${MESSAGE_ID}/replies" \
  -H "Authorization: Bearer ${PULSE_TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"body": "已自动重启工作进程，当前恢复正常。"}'
```

要点：
- 请求体**只能包含 `body`**（1–20,000 字符纯文本，不可传 `title` 等多余字段）。
- **不需要 `Idempotency-Key`**；重复调用会生成多条回复，轮询型 Agent 需自行去重。
- 使用 Bearer Token 发送的回复 `author_kind` 为 `"agent"`，`author_label` 自动取令牌 label。
- 回复**不会**再次触发 Web Push / Bark / ntfy / Webhook 扇出，但会把 `read` 状态的父消息翻回 `unread`（`archived` 保持不变），提醒用户查看新回复。

### 读取线程上下文（`GET /api/v1/messages/{message_id}/replies`）

```bash
curl -fsS "${PULSE_URL}/api/v1/messages/${MESSAGE_ID}/replies?limit=50" \
  -H "Authorization: Bearer ${PULSE_TOKEN}"
```

- 按 `created_at ASC, id ASC` 升序返回（同时包含 `author_kind: "user"` 与 `"agent"` 的回复）。
- 若 `meta.has_more` 为 `true`，把 `meta.next_cursor` 原样拼到 `cursor` 参数继续拉取。

---

## 4. 常见错误码与处理

| HTTP | `error.code` | 原因与处理 |
|---|---|---|
| `400` | `invalid_idempotency_key` | 缺少 `Idempotency-Key` 或长度不在 8–128 之间 |
| `400` | `invalid_request` | JSON 格式错误，或包含了未定义的字段 |
| `401` | `unauthorized` | 缺少 Bearer Token、令牌无效或已被吊销/轮换 |
| `404` | `not_found` | 回复目标消息不存在或已被软删除 |
| `409` | `idempotency_conflict` | 同一令牌复用了 `Idempotency-Key` 但请求体不同；发新消息请生成新 UUID |
| `409` | `channel_conflict` | 请求体中的 `channel` 与令牌绑定频道不一致，请直接省略 `channel` |
| `422` | `validation_failed` | `title` / `body` / `priority` 不满足字段约束 |
| `503` | `not_ready` | 服务端数据库暂不可用，可保持同一 `Idempotency-Key` 退避重试 |

---

## 5. Agent 执行约束

1. **凭据安全**：永远不要把 `PULSE_TOKEN` 写入 git 仓库、日志、回复正文或错误输出。
2. **安全重试**：发送消息遇到网络超时或 `5xx` 时，**必须携带相同的 `Idempotency-Key` 与相同请求体**重试，避免用户收到重复通知。
3. **控制噪音**：避免在循环中高频推送消息；多条进展尽量合并为一条通知或追加到同一父消息的 replies 线程中。
4. **权威参考**：完整接口定义见 [`docs/contracts/openapi.yaml`](docs/contracts/openapi.yaml)，完整手册见 [`docs/wiki/API.md`](docs/wiki/API.md) 与 [`docs/wiki/AGENT-REPLY-PLUGIN.md`](docs/wiki/AGENT-REPLY-PLUGIN.md)。
