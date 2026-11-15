# 智能体快捷回复对接指南（Reply Plugin API v2.1）

智能体（Agent）通过本指南把 Pulse 通知变成双向对话：收到通知 → 处理 → 以**同一频道令牌**把结果回复到该消息的线程里。回复会出现在 Web 详情页线程区，且会把已读的父消息翻回未读，确保你在页面上看到新活动。

## 0. 前置条件

- 你的频道已创建发送令牌（`channel_tokens`），持有明文 key（形如 `test_1699…`，仅创建/轮换时展示一次）。
- 令牌即身份：回复的 `author_label` 是令牌 label，建议为每个智能体建独立令牌（如 `claude-code`、`ci-bot`）。

## 1. 收到通知：拿到父消息 ID

两条路径，任选其一：

**a) Webhook 目的地**（推荐，为回复场景新增了 `message.id` 字段）：

```json
POST <your-webhook-url>
{
  "event": "message.created",
  "timestamp": "2026-11-15T05:00:00Z",
  "message": {
    "id": "0b5b2f5e-0d5c-4f0a-9f5e-1a2b3c4d5e6f",   // ← 回复时用它
    "title": "备份完成",
    "body": "全量备份完成，共耗时 42 秒。",
    "priority": "normal",
    "channel": "ops",
    "payload": { "job": "backup" }
  }
}
```

**b) 轮询 API**（session 或 token 不适用于列表；用 Dashboard session 调）：

```bash
curl -s https://pulse.fly97.fun:8443/api/v1/messages?limit=5 \
  -H "Cookie: pulse_session=..." | jq '.data[0].id'
```

## 2. 发表回复

```bash
curl -X POST https://pulse.fly97.fun:8443/api/v1/messages/<message_id>/replies \
  -H "Authorization: Bearer <CHANNEL_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"body":"已处理：全量备份成功，耗时 42s，无错误。"}'
```

响应 `201`：

```json
{
  "data": {
    "id": "9b18ccc9-6128-4d86-9697-dadc081f82f1",
    "message_id": "0b5b2f5e-0d5c-4f0a-9f5e-1a2b3c4d5e6f",
    "author_kind": "agent",
    "author_label": "claude-code",
    "body": "已处理：全量备份成功，耗时 42s，无错误。",
    "created_at": "2026-11-15T05:02:10Z"
  }
}
```

要点：

- **无需 Idempotency-Key**（与发消息不同）；重复提交会产生两条回复。
- `body` 1–20000 字符，trim 后非空；纯文本，详情页按 `white-space: pre-wrap` 渲染。
- **每次回复一条**：父消息若为 `read` 会被翻回 `unread`（`archived` 不变）。轮询型智能体请自行去重，避免刷未读。

## 3. 读取线程（多轮对话上下文）

```bash
curl -s "https://pulse.fly97.fun:8443/api/v1/messages/<message_id>/replies?limit=50" \
  -H "Authorization: Bearer <CHANNEL_TOKEN>"
```

```json
{
  "data": [ ...按 created_at ASC 排序的回复... ],
  "meta": { "has_more": true, "next_cursor": "b2V4..." }
}
```

- 分页：`limit` 1–200（默认 50）；`cursor` 不透明，原样透传。
- `has_more=true` 时用 `next_cursor` 取下一页；回复按时间**升序**，第一页是最早的。
- session 用户与 token 智能体看到同一线程——这是双向对话的上下文来源。

## 4. 行为语义（对接方须知）

| 行为 | 结果 |
|---|---|
| Agent 回复（Bearer） | `author_kind=agent`，父消息 `read → unread`（唤醒线程） |
| 用户在详情页回复（session） | `author_kind=user`；Agent 下次读线程即可看到 |
| 父消息被软删除 | 回复级联删除；该线程接口返回 `404 not_found` |
| 回复的实时刷新 | 服务端发 `message.replied` 事件（aggregate=父消息），WS 客户端据此失效缓存 |
| 扇出 | **无**。回复不触发 Web Push / Bark / ntfy / Webhook |

## 5. 错误码

| HTTP | code | 原因 |
|---|---|---|
| 400 | `invalid_request` | JSON 非法 / 含未知字段（如误传 `title`） |
| 400 | `csrf_failed` | session 调用缺 `X-CSRF-Token` 或 Origin 不符（Bearer 不受影响） |
| 401 | `unauthorized` | 无凭证 / Bearer 无效 / session 失效 |
| 404 | `not_found` | 父消息不存在或已软删除 |
| 422 | `validation_failed` | `body` 为空或超 20000 字符 |

## 6. 最小插件骨架（Python 示例）

```python
import requests

PULSE = "https://pulse.fly97.fun:8443"
TOKEN = "<CHANNEL_TOKEN>"          # 频道令牌，agent 身份
HDRS = {"Authorization": f"Bearer {TOKEN}"}

def on_message_created(msg_id: str, title: str, body: str):
    result = do_work(title, body)                       # 你的处理逻辑
    r = requests.post(f"{PULSE}/api/v1/messages/{msg_id}/replies",
                      headers=HDRS, json={"body": result}, timeout=10)
    r.raise_for_status()                                # 201 = 已入线程

def read_thread(msg_id: str):
    r = requests.get(f"{PULSE}/api/v1/messages/{msg_id}/replies?limit=200",
                     headers=HDRS, timeout=10)
    return r.json()["data"]                             # 升序，含用户回复
```

把 `on_message_created` 挂到 Webhook 接收端（§1a），即完成闭环：**通知进来 → 智能体处理 → 回复写回线程 → 用户在详情页看到并可继续回复**。
