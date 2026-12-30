# Pulse

> 个人通知中心：Go 后端 + React PWA 前端，契约优先，单镜像部署。

一个仓库、一个镜像。Go 服务同时提供 REST/WS API 与内嵌的前端（`//go:embed`），前后端版本一致、同源免 CORS，部署只需一个容器加 PostgreSQL。配套原生 Android 客户端见 [pulse-android](../pulse-android)。

| 目录 | 内容 |
|---|---|
| `cmd/` `internal/` `migrations/` | Go 后端（Chi + pgx，仅依赖 PostgreSQL） |
| `web/` | React 19 + Vite + Tailwind 的 PWA 前端 |
| `docs/contracts/` | 权威接口契约（OpenAPI 3.1 + WS JSON Schema，v2.1） |
| `docs/wiki/API.md` | 完整开发者接入手册 |
| `deployments/kubernetes/` | Kubernetes 部署示例清单 |

---

## 界面预览

> 下图为脱敏示例界面，展示桌面 Web 控制台、移动端 4-Tab PWA、策略频道收敛（原生 `#tag` 弱聚合）以及接收端设备级标签屏蔽（`muted_tags`）。

![Pulse Web 控制台与移动端 PWA](docs/screenshots/web-pwa-overview.png)

![策略频道收敛与设备级标签屏蔽](docs/screenshots/web-routing-dark.png)

---

## 快速开始（Docker Compose，5 分钟跑通）

环境要求：Docker 与 Docker Compose。

### 1. 生成环境变量文件

```bash
cp .env.example .env
```

编辑 `.env`，至少填入以下必需项（如暂不需要 Web Push，可先留空 `PULSE_VAPID_*`）：

```bash
# 生成 32+ 字节加密密钥（用于加密存储推送订阅与会话状态）
openssl rand -hex 32

# 生成一次性管理员会话令牌（不配 OIDC 时用该令牌登录 Web/Android 端）
openssl rand -hex 24

# （可选）生成 Web Push VAPID 公私钥对
npx web-push generate-vapid-keys
```

将生成的值写入 `.env`：

```env
PULSE_SESSION_TOKEN=<上一步生成的会话令牌>
PULSE_DATA_ENCRYPTION_KEY=<上一步生成的 32 字节以上随机串>
# 如需浏览器 Web Push：
PULSE_VAPID_PUBLIC_KEY=<Public Key>
PULSE_VAPID_PRIVATE_KEY=<Private Key>
PULSE_VAPID_SUBJECT=mailto:admin@example.com
```

### 2. 启动服务

```bash
docker compose up -d --build
```

服务默认监听 `http://localhost:8080`（可通过 `.env` 中的 `PULSE_PORT` 修改）：
- 健康检查：`curl http://localhost:8080/healthz`
- Web 控制台：浏览器打开 `http://localhost:8080`，输入 `PULSE_SESSION_TOKEN` 登录即可创建频道、铸造发送令牌并订阅推送。

### 3. 生产反向代理要点（Nginx / Caddy / Traefik）

生产环境建议挂 HTTPS 反向代理（Web Push 与浏览器 Service Worker 均要求 HTTPS），注意两点：
- **支持 WebSocket 升级**：`/api/v1/ws` 需透传 `Upgrade` / `Connection` 头，且建议将空闲读取超时设为 `≥ 180s`；
- **`/api/*` 直通免前置网关鉴权**：如果前端挂了 Authelia / Authentik 等前置 `forwardAuth`，请放行 `/api/*`、`/icons/icon-192.png`、`/icons/badge-96.png`，否则外部脚本的 Bearer Token 与锁屏通知图标会被拦截。参考 [deployments/kubernetes/example.yaml](deployments/kubernetes/example.yaml)。

---

## API 快速调用示例

1. 在 Pulse Web 后台创建频道（如 `deploys`），配置 Web Push / FCM / Bark / ntfy / Webhook 目的地，并生成发送令牌（`pch_...`，仅展示一次）。
2. 使用该令牌发送消息（令牌决定频道，无需再传 `channel`）：

```bash
curl -X POST http://localhost:8080/api/v1/messages \
  -H "Authorization: Bearer <CHANNEL_TOKEN>" \
  -H "Idempotency-Key: $(uuidgen)" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "备份完成",
    "body": "全量备份完成，共耗时 42 秒。",
    "priority": "high",
    "tags": ["backup", "ops"]
  }'
```

详尽的接口调用手册与多语言示例请查阅 **[docs/wiki/API.md](docs/wiki/API.md)**。

---

## 后端架构设计

单进程 Go 服务部署在 PostgreSQL 之上。**频道是唯一的路由对象**：每个频道拥有自己的发送令牌、送达目的地（Bark / ntfy / Webhook）和设备推送范围（Web Push / Android FCM）。所有业务状态变更及其关联的 Outbox 领域事件均在**同一个数据库事务**中提交；后台 Worker 异步并行派发至 WebSocket、Web Push、FCM 以及外部渠道，并执行指数退避重试与过期数据裁剪。

```
[ 消息生产 POST /api/v1/messages ]
  │  Bearer <channel token>（令牌决定频道）
  ├── 1. 事务写入 (messages + outbox_events + delivery_attempts)
  │
  ├── 2. 扇出判定
  │     ├── 设备推送：频道 push_enabled + all/selected 设备范围（Web Push / Android FCM）
  │     └── 目的地：频道绑定的 Bark / ntfy / Webhook（各自 min_priority）
  │
  └── 3. 异步调度 Worker (FOR UPDATE SKIP LOCKED)
        ├── Web Push (VAPID / RFC 8292 自签)
        ├── Android FCM (HTTP v1，非 low 优先级默认 high 唤醒休眠设备)
        ├── iOS Bark (Critical Alert 强提醒 / 持续响铃 30s)
        ├── ntfy 外部通道 (Topic 订阅)
        └── 自定义 Webhook 转发
```

---

## 环境变量配置

| 变量名 | 必填 | 默认值 | 说明 |
|---|:---:|---|---|
| `PULSE_HTTP_ADDR` | 否 | `:8080` | HTTP 监听端口与地址 |
| `PULSE_DATABASE_URL` | **是** | — | PostgreSQL 连接串（`postgres://user:pass@host:5432/dbname`） |
| `PULSE_MIGRATIONS_DIR` | 否 | `migrations` | SQL 迁移文件目录路径 |
| `PULSE_VERSION` | 否 | `dev` | 健康检查与状态接口上报的版本号 |
| `PULSE_LOG_LEVEL` | 否 | `info` | 日志级别：`debug` / `info` / `warn` / `error` |
| `PULSE_ALLOWED_ORIGINS` | 否 | — | 附加跨域白名单（逗号分隔，如 `http://localhost:5173`） |
| `PULSE_SESSION_TOKEN` | 无 OIDC 时必填 | — | 单用户静态会话令牌（启用 OIDC 时自动忽略） |
| `PULSE_OIDC_ISSUER` | OIDC 必填 | — | OIDC IdP Issuer，例如 `https://sso.example.com` |
| `PULSE_OIDC_CLIENT_ID` | OIDC 必填 | — | OIDC Client ID，例如 `pulse` |
| `PULSE_OIDC_CLIENT_SECRET` | OIDC 必填 | — | OIDC Client Secret 明文 |
| `PULSE_OIDC_REDIRECT_URL` | OIDC 必填 | — | 回调地址，例如 `https://pulse.example.com/api/v1/auth/callback` |
| `PULSE_OIDC_POST_LOGOUT_REDIRECT_URL` | 否 | — | RP-Initiated Logout 后跳回地址 |
| `PULSE_OIDC_SCOPES` | 否 | `openid profile email groups` | OIDC scopes |
| `PULSE_SESSION_TTL_HOURS` | 否 | `720` | OIDC 会话有效期（1–8760 小时） |
| `PULSE_ALLOWED_USER` | 否 | — | 限制只允许该 sub / username / email 登录 |
| `PULSE_DATA_ENCRYPTION_KEY` | 推送/OIDC 必填 | — | 至少 32 字符，用于 AES-GCM 加密存储推送订阅与 OIDC 状态 |
| `PULSE_VAPID_PUBLIC_KEY` | Web Push 必填 | — | Web Push VAPID 公钥 |
| `PULSE_VAPID_PRIVATE_KEY` | Web Push 必填 | — | Web Push VAPID 私钥（严禁外泄） |
| `PULSE_VAPID_SUBJECT` | 否 | `mailto:admin@example.com` | VAPID 联系人 Subject |
| `PULSE_FCM_PROJECT_ID` | FCM 可选 | — | Firebase / Google Cloud 项目 ID（与 `PULSE_FCM_CREDENTIALS_FILE` 成对设置） |
| `PULSE_FCM_CREDENTIALS_FILE` | FCM 可选 | — | Firebase 服务账号 JSON 密钥文件路径（标准 OAuth2 JWT 流） |
| `PULSE_SHUTDOWN_TIMEOUT_SECONDS` | 否 | `10` | 优雅停机超时时间（1–300 秒） |

### 可选 FCM 推送（HTTP v1）

服务端支持通过 FCM HTTP v1（标准 OAuth2 服务账号 JWT 流，无 Firebase Admin SDK 依赖）向原生 Android 客户端投递 data-only 推送：

- 同时配置 `PULSE_FCM_PROJECT_ID` 与 `PULSE_FCM_CREDENTIALS_FILE` 启用；缺任一项则启动报错，完全不配置则关闭 FCM 且不影响其他通道；
- 为避免 Android Doze 休眠延迟，除显式 `priority: "low"` 外，其余消息均以 FCM `"high"` 优先级下发；
- 令牌失效（`UNREGISTERED` / `SENDER_ID_MISMATCH` / HTTP 410）按本次投递令牌比对后自动清理；`THIRD_PARTY_AUTH_ERROR` 等凭据配置错误只重试、不清令牌。

---

## 本地开发与测试

环境要求：Go 1.26+、Node.js 20+、Docker & Docker Compose。

```bash
# 单镜像构建（先构建 web/，再通过 go:embed 嵌入 Go 二进制）
docker build -t pulse .

# 后端单元测试
go test ./...

# 前端本地开发（PULSE_API_PROXY 指向后端）
cd web && npm ci && npm run dev

# 集成测试（需要独立测试 PostgreSQL）
POSTGRES_DB=pulse_test POSTGRES_PASSWORD=pulse-test-only POSTGRES_PORT=15432 docker compose -p pulse-test up -d postgres
PULSE_TEST_DATABASE_URL='postgres://pulse:pulse-test-only@localhost:15432/pulse_test?sslmode=disable' go test ./internal/integration -count=1 -v
POSTGRES_DB=pulse_test POSTGRES_PASSWORD=pulse-test-only POSTGRES_PORT=15432 docker compose -p pulse-test down -v
```

---

## 契约与文档

- `skills/pulse-deploy/SKILL.md` — AI Agent 一键部署与构建 Skill
- `SKILL.md` — AI Agent 消息发送与线程回复 Skill（`pulse-notify`）
- `docs/contracts/openapi.yaml` — Pulse v2.1 REST API 规范（OpenAPI 3.1）
- `docs/contracts/websocket-v1.schema.json` — WebSocket 控制与事件帧 JSON Schema
- `docs/wiki/API.md` — 开发者接入指南与多语言代码示例
- `docs/wiki/AGENT-REPLY-PLUGIN.md` — 智能体快捷回复对接指南（v2.1）

## License

本项目基于 [Apache License 2.0](LICENSE) 开源。
