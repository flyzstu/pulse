# 任务书：实现 Pulse Personal Notification Hub 后端（Go）— 契约 v1.1

> 本任务书自包含。你（后端开发 agent）之前没有任何上下文，所有需要的信息都在这里或指向的契约文件中。
> 语言：Go。数据库：PostgreSQL。交付形式：可独立运行的 HTTP + WebSocket 服务。

---

## 0. 角色与最高约束

你是 Pulse 后端的实现者。Pulse 是**单用户**个人通知中心：一个部署只服务一个用户，消息状态跨全部设备全局共享。

**最高约束（违反任何一条即任务失败）：**

1. `docs/contracts/pulse-contract-v1/` 下的文件是唯一接口契约，你**不得修改**它们。若认为契约有缺陷或缺失，输出"契约问题清单"章节并在交付说明中列出，**不要自行发明端点、字段、状态或错误码**。
2. 只实现契约中存在的端点。`POST /api/v1/messages` 使用 Source Bearer API Key 认证（供集成方发消息）；**仪表盘会话（cookie）不允许创建消息**——即使请求合法也必须 401。
3. Source API Key 只用于消息接入。它**不得**用于任何 `/api/v1/*` 管理端点；你只在创建/轮换响应中返回一次明文，库中只存哈希。
4. v1.0 README 的 frozen decisions 不变：全局已读状态；全局单调 sequence（空洞合法，禁止用数字连续性判断丢事件）；`created_at DESC, id DESC` 排序；opaque cursor 与筛选绑定；软删除独立于归档；REST 为权威数据源、WS 为通知通道。

## 1. 先读这些文件（按顺序）

1. `docs/contracts/pulse-contract-v1/README.md` — 协议规则总纲
2. `docs/contracts/pulse-contract-v1/openapi.yaml` — REST 契约（OpenAPI 3.1，**version 1.1.0**；含 `x-realtime` 与 `x-error-codes` 扩展）
3. `docs/contracts/pulse-contract-v1/websocket-v1.schema.json` — WS 帧的 JSON Schema（2020-12）
4. `docs/contracts/pulse-contract-v1/AMENDMENTS-v1.1.md` — v1.1 修订：FROZEN 项必须实现；PROPOSED 项默认实现、可在交付说明中提出复议
5. `docs/contracts/pulse-contract-v1/push-payload-v1.schema.json` — Web Push 通知体
6. `docs/contracts/pulse-contract-v1/behaviors.md` — 行为断言表 B01–B28（验收依据）

## 2. v1.1 修订摘要（相对 v1.0 的新增约定）

| # | 内容 | 状态 |
|---|---|---|
| A1 | WS 端点 `GET /api/v1/ws?ticket=<ticket>`；ticket 单次、30s TTL；无效 → upgrade 阶段 401 | FROZEN |
| A2 | 心跳：`server.connected` 带 `heartbeat_interval_seconds`（≥5）；客户端按此间隔发 `client.ping`；服务端 2× 间隔无 ping 可断开 | FROZEN |
| A3 | CSRF：POST/PATCH/DELETE 必须带 `X-Requested-With: Pulse`，缺失 → 403 `csrf_required`（可增强，不可移除该头校验） | FROZEN(头)/PROPOSED(增强) |
| A4 | 错误 `code` 稳定枚举（见 openapi `x-error-codes` 与本文 §7）；不得重命名，可新增 | FROZEN(清单) |
| A5 | Web Push payload 见 `push-payload-v1.schema.json`；未知字段客户端会忽略 | FROZEN |
| A6 | 事件保留期 ≥1000 条或 ≥24h（取大），超出 → 410 / `server.resync_required{reason:"cursor_expired"}` | PROPOSED |
| A7 | 会话建立：`GET /api/v1/session/bootstrap?token=$PULSE_BOOTSTRAP_TOKEN` → 204 + Set-Cookie；未设 env 时该端点 404 | PROPOSED |

## 3. 技术要求（Go）

- Go ≥ 1.22；模块名自定（如 `github.com/<you>/pulse-server`）。
- 路由：标准库 `net/http`（1.22 method+pattern mux）或 `chi`，二选一。
- PostgreSQL 访问：`github.com/jackc/pgx/v5`（pgxpool）。
- WebSocket：`github.com/coder/websocket`（原 nhooyr）或 `gorilla/websocket`。
- 数据库迁移：`golang-migrate/migrate` 或 `pressly/goose`，SQL 文件入库内嵌。
- 校验 WS 帧：开发/测试用 `github.com/santhosh-tekuri/jsonschema` 或 `qmuntal/jsonschema` 加载 `websocket-v1.schema.json` 校验出帧。
- 配置全部走环境变量（给出 `.env.example`）：`DATABASE_URL`、`PORT`、`PULSE_BOOTSTRAP_TOKEN`、`VAPID_PUBLIC_KEY`、`VAPID_PRIVATE_KEY`、`EVENT_RETENTION_MIN`（默认 1000）。
- 生产必须可运行在反向代理（HTTPS）之后；本地开发允许纯 HTTP。
- 提供 `docker-compose.yml`（postgres + server）与 `Makefile`（`make run / test / migrate`）。

## 4. 数据模型（建议，可按需调整但语义不得偏离契约）

```sql
-- 会话
sessions        (token_hash PK, created_at, expires_at)          -- cookie 值存哈希
-- 消息
channels        (id uuid PK, slug text UNIQUE, name text, description text NULL, created_at timestamptz)
sources         (id uuid PK, name text UNIQUE, type text CHECK in ('http','websocket','agent','system'),
                 description text NULL, enabled bool, key_hash text NULL, key_prefix text NULL,
                 last_seen_at timestamptz NULL, created_at timestamptz)
messages        (id uuid PK, title text, body text NULL, source_id uuid REFERENCES sources,
                 channel_id uuid REFERENCES channels, priority text, status text CHECK in ('unread','read','archived'),
                 starred bool, dedup_key text NULL, payload jsonb NULL,
                 created_at timestamptz, read_at timestamptz NULL, archived_at timestamptz NULL,
                 deleted_at timestamptz NULL)                     -- 软删除；列表/回放一律 WHERE deleted_at IS NULL
CREATE INDEX ON messages (created_at DESC, id DESC);
-- 设备与推送
devices               (id uuid PK, installation_id text UNIQUE, name text, platform text,
                       user_agent text NULL, enabled bool, last_seen_at timestamptz, created_at timestamptz)
push_subscriptions    (id uuid PK, device_id uuid REFERENCES devices ON DELETE CASCADE,
                       endpoint text UNIQUE, expiration_time bigint NULL, keys_p256dh text, keys_auth text,
                       created_at timestamptz)
-- 事件（事务性 outbox）
event_sequence  (seq bigint PRIMARY KEY GENERATED ALWAYS AS IDENTITY)   -- 全局 sequence；回滚产生空洞属预期
events          (sequence bigint PK, id uuid, type text, version int, occurred_at timestamptz,
                 aggregate_type text, aggregate_id uuid, data jsonb)
CREATE INDEX ON events (sequence);
-- 设置（单用户单行）
settings        (id bool PK DEFAULT true, theme text, default_channel text,
                 push_enabled bool, quiet_hours jsonb NULL)
```

要点：
- **业务写入与 outbox 事件同事务**（README：transactional outbox）。sequence 用独立 `event_sequence` 表的 identity 分配；事务回滚产生空洞属预期，不要补洞。
- 排序键 `(created_at DESC, id DESC)` 有复合索引；cursor = base64/加密编码的 `(created_at, id, 筛选指纹)`，**服务端必须校验指纹**，不匹配 → 400 `cursor_mismatch`。
- 消息创建时若 `channel` 不存在：按契约 `channel` 是自由 slug 字符串（无外键强制），建议服务端自动建 channel 或 422——二选一并在交付说明中注明。

## 5. 端点行为细则（对照 behaviors.md B01–B28）

逐条实现 `behaviors.md` 的断言。此处只列容易做错的：

- **B01/B27**：除 `/healthz`、`/readyz`、`/api/v1/session/bootstrap` 外，一切 `/api/v1/*` 无有效会话 → 401 `unauthenticated`。
- **B02**：`GET /api/v1/session/bootstrap?token=` 成功后 `Set-Cookie: pulse_session=<random>; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=2592000`。会话 token 库中存哈希。
- **B03**：POST/PATCH/DELETE 缺 `X-Requested-With` 头 → 403 `csrf_required`（在鉴权之前检查均可，但 401/403 优先级需一致并写进交付说明）。
- **B04/B05**：cursor 服务端签发与校验；筛选指纹 = [status, priority, channel, source_id, starred, q]。
- **B06/B07**：非法状态转移 409 `invalid_transition`；`read_at`/`archived_at` 由服务端维护（`read→unread` 清 `read_at`；离开 archived 清 `archived_at`；进入 archived 设 `archived_at`）。
- **B11**：WS resume 的高水位交接：收到 `client.resume` 时捕获当前 `H = 最新 sequence`，从存储回放 `(after, H]`，期间新事件缓冲，回放完发 `server.resumed{after_sequence, through_sequence:H, latest_sequence, has_more:false}`（内存内可一次回放；若分页则 `has_more=true` 并等待客户端 REST 续拉），然后切实时广播。
- **B12**：回放游标超保留期：REST → 410 `cursor_expired`；WS → `server.resync_required`（`reason:"cursor_expired"`，附 `requested_after_sequence`、`oldest_available_sequence`、`latest_sequence`）。
- **B14/B15**：`key_prefix` = 明文 key 前 12 字符；库中存 SHA-256 哈希。
- **B20**：upsert 以 `endpoint` 为幂等键；`keys.p256dh/auth` 必填。
- **B22/B23**：`POST /api/v1/messages` 必须带 `Authorization: Bearer <source key>`（哈希比对来源，来源身份不得取自 body）；`Idempotency-Key` 头必填（缺 → 400 或 422，`code` 自定并入交付说明）；同 key 同内容 → 200 返回原消息（`Location` 头指向资源），同 key 不同内容 → 409 `idempotency_conflict`。命中来源后更新 `sources.last_seen_at`。

## 6. WebSocket 协议（严格对照 websocket-v1.schema.json）

- 升级：`GET /api/v1/ws?ticket=`；ticket 从 `POST /api/v1/ws-ticket` 签发（内存或表均可，单次消费），无效 → 401 并销毁 socket。
- 连接后第一帧：`server.connected{connection_id, heartbeat_interval_seconds, server_time, latest_sequence}`。
- 处理 `client.ping` → `server.pong{request_id, server_time}`；`client.subscribe{data:{channels}}` → `server.subscribed{request_id, channels}`（订阅只是过滤器，不扩大授权）。
- 处理 `client.resume` → 见 B11。`after_sequence > 最新 sequence` → `server.error{code:"unknown_sequence", retryable:false}`。
- 出帧必须通过 Schema 校验（测试中强制，运行时建议开启）。
- 事件产生（业务写入同事务 outbox）后按订阅过滤广播 `serverEvent`；**允许至少一次投递**，客户端按 event id 幂等。
- 事件类型全集：`message.created|updated|read|unread|starred|unstarred|archived|restored|deleted`、`source.created|updated|deleted`、`device.updated`、`delivery.updated`。

## 7. 错误码枚举（稳定，见 openapi `x-error-codes`）

`unauthenticated`、`csrf_required`、`not_found`、`validation_failed`、`rate_limited`、`internal_error`、`invalid_cursor`、`cursor_mismatch`、`invalid_transition`、`idempotency_conflict`、`name_conflict`、`slug_conflict`、`channel_in_use`、`cursor_expired`。错误封套一律 `{"error":{"code","message","request_id","details?"}}`，`request_id` 为 uuid 并回写到响应头（建议 `X-Request-ID` 透传）。

## 8. 验收标准（全部满足才算完成）

1. `go build ./...`、`go vet ./...`、`gofmt -l .` 干净。
2. `go test ./...` 覆盖 behaviors.md **B01–B28** 每条至少一个集成测试（可用 httptest + 真实 PG testcontainer；WS 用真实 upgrade 测试）。
3. 契约符合性：用 `Schemathesis`（`schemathesis run openapi.yaml --base-url http://localhost:8080`，排除 source-key 的 POST /messages）无 5xx、无契约外响应结构。
4. 手工验收 transcript（交付说明附输出）：

```bash
# 1) 建立会话
curl -si "http://localhost:8080/api/v1/session/bootstrap?token=$PULSE_BOOTSTRAP_TOKEN"   # 204 + Set-Cookie
C="Cookie: $(curl -si ... | grep -i set-cookie | ...)"   # 取 pulse_session
# 2) 建频道/来源，轮换 key
curl -s -X POST -H "$C" -H "X-Requested-With: Pulse" -H "Content-Type: application/json" \
  -d '{"slug":"alerts","name":"Alerts"}' http://localhost:8080/api/v1/channels
curl -s -X POST -H "$C" -H "X-Requested-With: Pulse" -H "Content-Type: application/json" \
  -d '{"name":"HTTP Ingest","type":"http"}' http://localhost:8080/api/v1/sources   # 记录 api_key
# 3) 集成发消息（Bearer key + Idempotency-Key）
curl -s -X POST -H "Authorization: Bearer <api_key>" -H "Idempotency-Key: demo-001" \
  -H "Content-Type: application/json" \
  -d '{"title":"hello","body":"world","channel":"alerts","priority":"high"}' \
  http://localhost:8080/api/v1/messages          # 201；重放同请求 → 200
# 4) CSRF 缺头 → 403 csrf_required；无会话 → 401 unauthenticated
# 5) 列表分页：limit=2 → has_more/next_cursor；携 cursor 翻页到末尾 has_more=false
# 6) 状态转移：unread→read→archived→unread 全链路 200；构造非法转移 → 409 invalid_transition
# 7) WS：取 ticket → 连接 /api/v1/ws?ticket= → connected → resume(0) → 补发 → resumed → 实时
# 8) 事件过期模拟：after_sequence=0 且事件保留已裁剪 → 410 cursor_expired
```

5. Web Push：提供 `VAPID` 密钥生成说明（`go run` 小工具或文档），`GET /push/vapid-public-key` 返回真实公钥；订阅 upsert 存库；**推送发送服务可交付为独立 CLI**（`pulse-push send --subscription-id ... --message-id ...`，payload 符合 `push-payload-v1.schema.json`），不要求常驻服务。

## 9. 禁止事项

- 修改 `docs/contracts/` 下任何文件；需要变更 → 输出"契约问题清单"，走人工评审。
- 新增契约外端点（`/api/v1/session/bootstrap` 是 A7 PROPOSED 项，允许）。
- 在日志/错误追踪中输出完整 API key、session cookie、WS ticket。
- 用 sequence 数值连续性做丢失检测。
- 为仪表盘会话开放消息创建。

## 10. 交付物

1. 可运行的 Go 服务（`make run`）+ docker-compose + 迁移 + `.env.example`
2. `go test ./...` 全绿的 behaviors B01–B28 集成测试
3. 交付说明（DELIVERY.md）：架构一句话、目录结构、§8 transcript 输出、A6/A7 两个 PROPOSED 项的实现说明或复议理由、契约问题清单（如有）
