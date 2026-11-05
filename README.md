# Pulse 后端服务 (pulse-server)

> 个人通知中心与事件路由器后端服务。基于 Go (Chi + pgx) 单体模块化架构设计，仅依赖 PostgreSQL。

Authoritative 接口契约定义于 `docs/contracts/`，完整开发者调用文档见 `wiki/API.md`。

---

## 核心架构设计

单进程 Go 服务部署在 PostgreSQL 之上。所有业务状态变更及其关联的 Outbox 领域事件均在**同一个数据库事务**中提交；后台调度 Worker 异步并行派发任务至 WebSocket 实时客户端、浏览器 Web Push 以及外部通知渠道（Bark / ntfy / Webhook），并执行指数退避重试和过期事件数据裁剪。

```
[ 消息生产 POST /api/v1/messages ]
  │
  ├── 1. 事务写入 (messages + outbox_events)
  │
  ├── 2. 路由判定 (定向 devices 优先，缺省走 channel 订阅匹配)
  │
  └── 3. 异步调度 Worker (FOR UPDATE SKIP LOCKED)
        ├── Web Push (VAPID / RFC 8292 自签)
        ├── iOS Bark (Critical Alert 强提醒 / 持续响铃 30s)
        ├── ntfy 外部通道 (Topic 订阅)
        └── 自定义 Webhook 转发
```

### 目录与包职责

| 模块目录 | 核心职责 |
|---|---|
| `cmd/pulse` | 程序入口：配置加载、数据库迁移执行、HTTP 服务与 Worker 调度器启动、优雅停机 |
| `internal/app` | 环境变量配置解析与启动前严格校验 |
| `internal/database` | pgx 连接池初始化与 golang-migrate 迁移执行器 |
| `internal/httpapi` | REST/WS 路由处理器与中间件：请求 ID 追踪、Panic 恢复、访问日志、Prometheus 指标、来源 API Key 鉴权、Cookie 会话管理与 CSRF 双提交校验 |
| `internal/service` | 领域业务逻辑：会话管理、来源身份鉴权、事件流回放与全局水印 |
| `internal/outbox` | 基于全局单调自增 Sequence 的事务性发件箱写入 |
| `internal/worker` | 发件箱消费与投递调度：`FOR UPDATE SKIP LOCKED` 并发抢占、多通道发送、失败重试、过期订阅与数据裁剪 |
| `internal/push` | 多渠道输出插件：Web Push 发送器、Bark 关键提醒客户端、ntfy 客户端、通用 Webhook 发送器 |
| `internal/security` | 静态数据加密（基于 AES-GCM 保护订阅密钥及敏感凭证） |
| `migrations/` | 数据库 SQL 迁移文件，随容器镜像一同打包分发 |
| `wiki/` | 详尽开发者与集成 API 调用手册（包含 Python/Shell/GitHub Actions 接入示例） |

---

## 核心演进与能力体系 (v0.2.0)

1. **多通道并发扇出与定向投递**：
   - 支持向特定目标设备（`devices: ["iphone-main"]`）精准定向投递；
   - 缺省按频道订阅（Pub/Sub）广播，支持每台设备配置独立的 `min_priority` 提醒级别；
   - 覆盖 Web Push、Bark（绕过静音模式循环响铃 30 秒）、ntfy 及自定义 Webhook。
2. **设备全局唯一标识与趣味别名**：
   - 每台设备在系统内拥有系统 UUID 与全局唯一 `identifier`（正则 `^[a-z0-9][a-z0-9_-]{0,63}$`）；
   - 新设备首次接入自动分配趣味组合名称（如 `iPhone · swift-falcon`），支持用户随时修改并锁定防覆盖。
3. **事务发件箱与幂等保证**：
   - 消息生产强制要求 `Idempotency-Key`，天然免疫网络抖动重复发送；
   - 全局 monotonic `BIGINT` 序列，实时 WebSocket 与事件流按游标断点续传。
4. **安全加固**：
   - 外部消息生产仅认 Source Bearer Key，明文仅展示一次，服务端仅存 SHA-256 哈希；
   - 仪表盘全流程双提交 CSRF 校验（Origin 来源 + SameSite Cookie + X-CSRF-Token）；
   - Web Push 端点严格 SSRF 防护（拦截私网与环回地址，锁定 DNS 校验）。

---

## 环境变量配置

| 变量名 | 必填 | 默认值 | 说明 |
|---|:---:|---|---|
| `PULSE_HTTP_ADDR` | 否 | `:8080` | HTTP 监听端口与地址 |
| `PULSE_DATABASE_URL` | **是** | — | PostgreSQL 连接串 (`postgres://user:pass@host:5432/dbname`) |
| `PULSE_MIGRATIONS_DIR` | 否 | `migrations` | SQL 迁移文件目录路径 |
| `PULSE_VERSION` | 否 | `v0.2.0` | 健康检查与状态接口上报的版本号 |
| `PULSE_LOG_LEVEL` | 否 | `info` | 日志级别：`debug` / `info` / `warn` / `error` |
| `PULSE_ALLOWED_ORIGINS` | 否 | — | 附加跨域白名单（逗号分隔，如本地开发 `http://localhost:5173`） |
| `PULSE_SESSION_TOKEN` | 否 | — | 控制台初始 Bootstrap 会话密钥（存哈希一次性初始化） |
| `PULSE_DATA_ENCRYPTION_KEY` | 推送必填 | — | 至少 32 字符，用于加密存储 Web Push 凭据 |
| `PULSE_VAPID_PUBLIC_KEY` | 推送必填 | — | Web Push VAPID 公钥 |
| `PULSE_VAPID_PRIVATE_KEY` | 推送必填 | — | Web Push VAPID 私钥（严禁外泄） |
| `PULSE_VAPID_SUBJECT` | 否 | `mailto:admin@example.com` | VAPID 联系人 Subject |
| `PULSE_SHUTDOWN_TIMEOUT_SECONDS` | 否 | `10` | 优雅停机超时时间 (1–300 秒) |

---

## 本地开发与测试

环境要求：Go 1.26+，Docker & Docker Compose。

```bash
# 1. 复制环境变量模板并填入配置
cp .env.example .env

# 2. 启动本地 PostgreSQL 与服务
docker compose up --build

# 3. 运行单元测试
go test ./...

# 4. 运行集成测试（需要独立测试数据库）
POSTGRES_DB=pulse_test POSTGRES_PASSWORD=pulse-test-only POSTGRES_PORT=15432 docker compose -p pulse-test up -d postgres
PULSE_TEST_DATABASE_URL='postgres://pulse:pulse-test-only@localhost:15432/pulse_test?sslmode=disable' go test ./internal/integration -count=1 -v
POSTGRES_DB=pulse_test POSTGRES_PASSWORD=pulse-test-only POSTGRES_PORT=15432 docker compose -p pulse-test down -v
```

---

## API 快速调用示例

发送一条消息（支持定向指定设备）：

```bash
curl -X POST http://localhost:8080/api/v1/messages \
  -H "Authorization: Bearer <SOURCE_KEY>" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "备份完成",
    "body": "全量备份完成，共耗时 42 秒。",
    "channel": "deploys",
    "priority": "normal",
    "devices": ["iphone-main"]
  }'
```

详尽的接口调用手册请查阅：**[wiki/API.md](wiki/API.md)**。

---

## 契约与规范文件

- `docs/contracts/openapi.yaml` — Pulse v0.2.0 REST API 权威规范 (OpenAPI 3.1)
- `docs/contracts/AMENDMENTS-v0.2.0.md` — v0.2.0 增补修订备忘
- `docs/contracts/websocket-v1.schema.json` — WebSocket 控制与事件帧 JSON Schema
- `docs/contracts/README.md` — 协议决策与核心约定
- `wiki/API.md` — 完整开发者接入指南与多语言代码示例
