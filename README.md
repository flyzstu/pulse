# Pulse

> 个人通知中心：Go 后端 + React PWA 前端，契约优先，单镜像部署。

一个仓库、一个镜像。Go 服务同时提供 REST/WS API 与内嵌的前端（`//go:embed`），
因此前后端版本永远一致、同源无需 CORS，部署只需一个 Deployment。

| 目录 | 内容 |
|---|---|
| `cmd/` `internal/` `migrations/` | Go 后端（Chi + pgx，仅依赖 PostgreSQL） |
| `web/` | React 19 + Vite + Tailwind 的 PWA 前端 |
| `docs/contracts/` | 权威接口契约（OpenAPI 3.1 + WS JSON Schema，v2.1） |
| `docs/wiki/API.md` | 完整开发者接入手册 |
| `deployments/kubernetes/` | fly97 k0s 部署清单与 Authelia OIDC 接入说明 |

## 构建与运行

```bash
# 单镜像：多阶段构建会先构建 web/，再把它嵌入 Go 二进制
docker build -t pulse .

# 本地开发
go test ./...                    # 后端单测
cd web && npm ci && npm run dev  # 前端（PULSE_API_PROXY 指向后端）
```

后端可脱离前端独立构建（`internal/httpapi/static/` 里有占位页），但镜像构建总是包含真实产物。

---

## 后端架构设计

单进程 Go 服务部署在 PostgreSQL 之上。**频道是唯一的路由对象**：每个频道拥有自己的发送令牌、送达目的地（Bark / ntfy / Webhook）和 Web Push 设备范围。所有业务状态变更及其关联的 Outbox 领域事件均在**同一个数据库事务**中提交；后台调度 Worker 异步并行派发任务至 WebSocket 实时客户端、浏览器 Web Push 以及外部通知渠道，并执行指数退避重试和过期事件数据裁剪。

```
[ 消息生产 POST /api/v1/messages ]
  │  Bearer <channel token>（令牌决定频道）
  ├── 1. 事务写入 (messages + outbox_events + delivery_attempts)
  │
  ├── 2. 扇出判定
  │     ├── Web Push：频道 push_enabled + all/selected 设备范围
  │     └── 目的地：频道绑定的 Bark / ntfy / Webhook（各自 min_priority）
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
| `internal/httpapi` | REST/WS 路由处理器与中间件：请求 ID 追踪、Panic 恢复、访问日志、Prometheus 指标、频道令牌鉴权、Cookie 会话管理与 CSRF 双提交校验、频道/令牌/目的地/设备管理 |
| `internal/outbox` | 基于全局单调自增 Sequence 的事务性发件箱写入 |
| `internal/worker` | 发件箱消费与投递调度：`FOR UPDATE SKIP LOCKED` 并发抢占、多通道发送、失败重试（上限 10 次）、过期订阅与数据裁剪 |
| `internal/push` | 多渠道输出插件：Web Push 发送器、Bark 关键提醒客户端、ntfy 客户端、通用 Webhook 发送器 |
| `internal/security` | 静态数据加密（基于 AES-GCM 保护 Web Push 订阅密钥） |
| `migrations/` | 数据库 SQL 迁移文件，随容器镜像一同打包分发 |
| `docs/wiki/` | 详尽开发者与集成 API 调用手册（包含 Python/Shell/GitHub Actions 接入示例） |

---

## 核心能力体系 (v2.1)

1. **频道即路由**：
   - 一个频道同时配置发送令牌、外部目的地和 Web Push 范围；
   - 发送端只持有 Bearer token，**频道由 token 推导**，请求体不再选择频道；
   - 定向发送通过专用频道实现（只挂一个目的地，或 `push_scope=selected` 只选目标设备）。
2. **多目的地并发扇出**：
   - 每条目的地（Bark / ntfy / Webhook）独立生成投递任务，失败只重试该目的地；
   - 目的地支持最低优先级阈值；Web Push 支持设备级全局阈值；
   - 目的地敏感配置只写不读，API 返回 `"***"`。
3. **Web Push 设备范围**：
   - `push_enabled` 控制频道是否扇出到 Web Push；
   - `push_scope=all | selected` + `channel_push_devices` 精确控制目标设备。
4. **事务发件箱与幂等保证**：
   - 消息生产强制要求 `Idempotency-Key`，按 token 作用域去重；
   - 全局 monotonic `BIGINT` 序列，实时 WebSocket 与事件流按游标断点续传。
5. **安全加固**：
   - 频道令牌明文仅展示一次，服务端仅存 SHA-256 哈希；
   - 仪表盘使用 Authelia OIDC（授权码 + PKCE + state/nonce），每浏览器独立会话，支持 RP-Initiated Logout；
   - 仪表盘全流程双提交 CSRF 校验（Origin 来源 + SameSite Cookie + X-CSRF-Token）；
   - Web Push 端点严格 SSRF 防护（拦截私网与环回地址，锁定 DNS 校验）；
   - 目的地配置脱敏、日志不打印 config。

---

## 环境变量配置

| 变量名 | 必填 | 默认值 | 说明 |
|---|:---:|---|---|
| `PULSE_HTTP_ADDR` | 否 | `:8080` | HTTP 监听端口与地址 |
| `PULSE_DATABASE_URL` | **是** | — | PostgreSQL 连接串 (`postgres://user:pass@host:5432/dbname`) |
| `PULSE_MIGRATIONS_DIR` | 否 | `migrations` | SQL 迁移文件目录路径 |
| `PULSE_VERSION` | 否 | `dev` | 健康检查与状态接口上报的版本号（部署清单显式钉住发布版本） |
| `PULSE_LOG_LEVEL` | 否 | `info` | 日志级别：`debug` / `info` / `warn` / `error` |
| `PULSE_ALLOWED_ORIGINS` | 否 | — | 附加跨域白名单（逗号分隔，如本地开发 `http://localhost:5173`） |
| `PULSE_OIDC_ISSUER` | 生产必填 | — | Authelia issuer，例如 `https://sso.fly97.fun:8443` |
| `PULSE_OIDC_CLIENT_ID` | 生产必填 | — | OIDC client id，例如 `pulse` |
| `PULSE_OIDC_CLIENT_SECRET` | 生产必填 | — | OIDC client secret 明文（Authelia 侧存哈希） |
| `PULSE_OIDC_REDIRECT_URL` | 生产必填 | — | 必须与 Authelia `redirect_uris` 一致 |
| `PULSE_OIDC_POST_LOGOUT_REDIRECT_URL` | 否 | — | RP-Initiated Logout 后跳回地址 |
| `PULSE_OIDC_SCOPES` | 否 | `openid profile email groups` | OIDC scopes |
| `PULSE_SESSION_TTL_HOURS` | 否 | `720` | OIDC 会话有效期（1–8760 小时） |
| `PULSE_ALLOWED_USER` | 否 | — | 只允许该 sub/username/email 登录 |
| `PULSE_SESSION_TOKEN` | 否 | — | 仅 OIDC 未启用时的开发/break-glass 会话；OIDC 启用时忽略 |
| `PULSE_DATA_ENCRYPTION_KEY` | 推送/OIDC 必填 | — | 至少 32 字符，用于加密存储 Web Push 凭据、OIDC state 和 ID Token |
| `PULSE_VAPID_PUBLIC_KEY` | 推送必填 | — | Web Push VAPID 公钥 |
| `PULSE_VAPID_PRIVATE_KEY` | 推送必填 | — | Web Push VAPID 私钥（严禁外泄） |
| `PULSE_VAPID_SUBJECT` | 否 | `mailto:admin@example.com` | VAPID 联系人 Subject |
| `PULSE_FCM_PROJECT_ID` | 否 | — | 可选 FCM 投递：FCM/Google Cloud 项目 ID；与 `PULSE_FCM_CREDENTIALS_FILE` 必须成对设置 |
| `PULSE_FCM_CREDENTIALS_FILE` | 否 | — | 可选 FCM 投递：服务账号 JSON 密钥文件路径（标准 OAuth2 JWT 流，建议收紧文件权限）；完全不配置时 FCM 通道关闭，现有推送通道不受影响 |
| `PULSE_SHUTDOWN_TIMEOUT_SECONDS` | 否 | `10` | 优雅停机超时时间 (1–300 秒) |

---

---

### 可选 FCM 推送（HTTP v1）

服务端可向注册了 `fcm_token` 的设备投递消息（FCM HTTP v1，标准 OAuth2 服务账号 JWT 流，不依赖 Firebase Admin SDK）：

- 配置 `PULSE_FCM_PROJECT_ID` + `PULSE_FCM_CREDENTIALS_FILE` 启用；只配其一启动失败，完全不配置则 FCM 关闭，Web Push / Bark / ntfy / Webhook 行为不变；
- 消息按频道 `push_enabled`/`push_scope`/`min_priority` 扇出到设备，复用 worker 的指数退避重试与终态处理；
- 令牌失效（`UNREGISTERED`、`SENDER_ID_MISMATCH`、HTTP 410、registration token 无效）按**本次投递实际所用令牌比对**后清空 `fcm_token` 并停投（期间已轮换的新令牌不受影响），不再重试；`THIRD_PARTY_AUTH_ERROR` 等配置/凭据错误只重试、**绝不清令牌**；设备被禁用/撤销或令牌已注销后遗留的 pending 消息会在下一轮领取后立即终态，不会永久滞留；
- 注册/轮换 `POST /api/v1/devices`（`fcm_token`），注销 `DELETE /api/v1/devices/{device_id}/fcm`，均为会话 + CSRF 保护；
- **测试与联调限制**：投递链路由 `httptest` 模拟 OAuth2 token 端点与 FCM v1 端点完成单元测试（`internal/push/fcm_test.go`），并在**临时本地 PostgreSQL** 上跑真实迁移（v13→v14→down→up）与集成测试（`internal/integration/fcm_test.go`：注册/轮换/解绑、入队门控、worker 领取与 fake sender 投递、Web Push 回归、失效/轮换竞态），**未与真实 Firebase 项目联调、不发送真实通知**，上线前需用测试设备实测。

### 接入 Authelia OIDC

生产环境使用 Authelia 作为 OIDC IdP。客户端注册、密钥生成和 `pulse-secrets` 更新步骤见：
`deployments/kubernetes/authelia-oidc-client.md`。

后端 Pod 需要能访问 `PULSE_OIDC_ISSUER`（默认 `https://sso.fly97.fun:8443`）的 discovery、token 和 JWKS 端点。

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

1. 在 Pulse Web 后台创建频道 `deploys`，勾选 Web Push / 添加 Bark 目的地，并生成发送令牌。
2. 使用该令牌发送消息（令牌决定频道，无需再传 `channel`）：

```bash
curl -X POST http://localhost:8080/api/v1/messages \
  -H "Authorization: Bearer <CHANNEL_TOKEN>" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "备份完成",
    "body": "全量备份完成，共耗时 42 秒。",
    "priority": "normal"
  }'
```

详尽的接口调用手册请查阅：**[docs/wiki/API.md](docs/wiki/API.md)**。

---

## 契约与规范文件

- `docs/contracts/openapi.yaml` — Pulse v2.1 REST API 权威规范 (OpenAPI 3.1)
- `docs/contracts/AMENDMENTS-v2.0.md` — v2.0 破坏性变更与迁移说明
- `docs/contracts/AMENDMENTS-v2.1.md` — v2.1 消息回复（thread）增补说明
- `docs/contracts/websocket-v1.schema.json` — WebSocket 控制与事件帧 JSON Schema
- `docs/contracts/behaviors.md` — 前后端行为断言表
- `docs/contracts/README.md` — 协议决策与核心约定
- `docs/wiki/API.md` — 完整开发者接入指南与多语言代码示例
- `docs/wiki/AGENT-REPLY-PLUGIN.md` — 智能体快捷回复对接指南（v2.1）
