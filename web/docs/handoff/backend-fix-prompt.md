# 任务书：Pulse 后端（Go）契约符合性修复 — 2 项必修 + 1 项建议

> 你在维护 Pulse Personal Notification Hub 的 Go 后端（单用户通知中心，契约：`docs/contracts/pulse-contract-v1/`）。
> 一次独立契约审计发现了以下问题，请按本任务书修复。**范围仅限本任务书列出的内容**，不要顺手重构、不要修改契约文件、不要更改任何既有错误码/端点/字段。

## 背景事实（已验证，不要质疑重做）

- 审计时 `go build`、`go vet`、`gofmt` 干净；`CGO_ENABLED=0 PULSE_TEST_DATABASE_URL=<test pg> go test ./...` 全绿。
- 前端已确认：WS 连接顺序为 `server.connected → client.resume → client.subscribe`（连发）。
- 契约文档（v1.1 amendments）由前端侧负责更新，你不需要动 `docs/contracts/`。

---

## 修复 1（必修，高优先级）：Web Push payload 缺少 `message_id`

**位置**：`internal/worker/worker.go` 约 207 行，payload 构造：

```go
payload, _ := json.Marshal(map[string]any{"title": title, "body": body, "priority": priority})
```

**问题**：推送通知体缺少 `message_id`（schema 必填）与 `channel`。前端 Service Worker 依赖 `message_id` 在通知点击后跳转 `/inbox/{message_id}`；缺失时只能落回收件箱，通知去重（tag）也失效。

**契约依据**：`docs/contracts/pulse-contract-v1/push-payload-v1.schema.json` —— `message_id`（必填 uuid）、`title`、`body`、`priority`、`channel`，未知字段客户端忽略。

**要求**：

1. payload 改为至少包含：`message_id`（`delivery` 结构体已有 `MessageID`）、`title`、`body`、`priority`、`channel`（slug）。
2. `channel` slug：当前 claim 查询（worker.go:192）只选了 `m.channel_id`，需要 JOIN `channels` 取 `slug`（注意 `delivery` 结构体与 `Scan` 顺序同步更新）。
3. `message_id` 序列化为 uuid 字符串（不是对象）。

**验收**：新增/扩展一个 worker 测试，断言构造出的 payload JSON 含 `message_id`（与消息 uuid 一致）和 `channel` slug，且整体可对 `push-payload-v1.schema.json` 校验通过。

---

## 修复 2（必修，中优先级）：`client.resume` 进行中收到 `client.subscribe` 会吞掉回放

**位置**：`internal/httpapi/websocket.go`，`client.subscribe` 分支（约 125 行）无条件 `cancelStream()`。

**问题**：前端连接后按顺序发送 `client.resume` → `client.subscribe`。subscribe 会取消进行中的 resume 回放 goroutine：`server.resumed` 不再发出，`(after, H]` 区间的事件既不补发也无任何报告，客户端事件静默丢失。审计中实测复现过一次（resume 后直接收到 `server.error`，回放被吞）。事件丢失违反契约 README 的"至少一次投递"语义。

**要求**（保持既有帧语义，选最小正确实现）：

1. 将"当前订阅过滤器"改为原子可更新状态（如 `atomic.Value` / mutex 保护的字段）。`client.subscribe` 只做三件事：校验、更新过滤器、回复 `server.subscribed`。**不再取消任何进行中的回放。**
2. 回放循环（`resumeEvents`）与实时流（`streamLiveEvents`）在发送事件前按**当前过滤器**判断（与 `matchesChannels` 一致的语义：空过滤器=全部）。
3. `server.resumed` 必须在回放完成后照常发送。
4. 若 `client.resume` 的 `after_sequence` 晚于当前高水位，维持现有 `server.error{code:"invalid_sequence", retryable:false}` 行为。

**验收**：新增集成测试——连接后立即连发 `resume{after_sequence:0}` + `subscribe{channels:[...]}`，断言：
- 高水位 H 的全部事件都被送达（含 subscribe 之前产生的、不属于过滤通道的事件——过滤器为空期不丢弃）；
- `server.resumed{has_more:false, through_sequence>=H}` 到达；
- 之后新产生的变更通过实时流送达。

---

## 修复 3（建议，低优先级）：开发代理场景的 Origin 白名单

**位置**：`internal/httpapi/auth.go` 的 `sameOrigin()`（约 78-84 行）。

**问题**：CSRF 的 Origin 校验要求 `Origin == scheme://Host`。前端生产同源部署没问题，但开发时前端经 Vite 代理（`changeOrigin` 重写了 Host），`Origin`（如 `http://localhost:5173`）与 `Host`（`localhost:8080`）不一致 → 所有变更请求 400 `csrf_failed`，本地联调无法进行。

**要求**：

1. 新增环境变量 `PULSE_ALLOWED_ORIGINS`（逗号分隔，如 `http://localhost:5173,http://127.0.0.1:5173`），加入 `.env.example` 并在 `internal/app/config.go` 解析。
2. `sameOrigin()` 在原有 Host 匹配之外，接受 Origin 精确命中该列表（常量时间比较不必要，普通 EqualFold 即可）。
3. 默认空 = 行为与现在完全一致（仅同源）。生产不配置即不受影响。
4. `.env.example` 补充一行注释说明用途。

---

## 验证与交付

1. `go build ./...`、`go vet ./...`、`gofmt -l .` 干净。
2. `CGO_ENABLED=0 PULSE_TEST_DATABASE_URL=<test pg> go test ./...` 全绿（新增两个测试见上）。
3. 手工 transcript（附输出到交付说明）：
   - 连接 WS 后连发 resume+subscribe，观察帧序：补发完整 + `server.resumed` + `server.subscribed`，无静默丢失；
   - 触发一次消息变更，断言实时推送 payload 含 `message_id`；
   - 设置 `PULSE_ALLOWED_ORIGINS=http://localhost:5173` 后，模拟 `Origin: http://localhost:5173` 的带 CSRF 头变更请求 → 非 csrf_failed。
4. 交付说明（DELIVERY 或 PR 描述）：改动文件清单、测试名、与旧行为的差异点。

## 禁止事项

- 修改 `docs/contracts/` 下任何文件（v1.1 文档由前端侧同步更新）。
- 更改任何既有 HTTP 状态码、`error.code` 字符串、字段名、端点路径。
- 把 ticket/session/API key 写入日志。
- 除上述三处外的"顺手优化"。
