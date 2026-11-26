# Pulse — 个人通知中心（Web / PWA 前端）

> 安静。清晰。智能。（Quiet. Clear. Intelligent.）

Pulse 是一个面向个人用户的统一消息推送与管理中心：来自 HTTP API、WebSocket、Agent、系统事件、Kubernetes、Redis、GitHub 等来源的消息，在这里统一接收、查看和管理。

本仓库是 Pulse 的 Web / PWA 前端，**契约优先**实现——全部接口行为严格遵循 `docs/contracts/pulse-contract-v1/`（OpenAPI 3.1 + WebSocket JSON Schema，**v2.1**），通过 Session Cookie 对接真实 Go 后端。

两条铁律：

- **REST 是唯一权威数据源**；WebSocket 只做实时通知，前端收到事件后仅失效缓存并回源 REST。
- **读状态全局共享**：已读/归档/星标全部在服务端，本地不保存任何消息状态副本。

---

## v2.1 核心模型

**频道 = 路由**：每个频道拥有发送令牌、送达目的地（Bark / ntfy / Webhook）和 Web Push 设备范围。

- 发送端只持有频道 token，**消息不再指定频道或设备**；
- 定向发送通过专用频道实现（只挂一个目的地，或 Web Push 只选目标设备）；
- 设备只负责浏览器推送订阅与全局最低优先级，不再承载外部通道配置。

---

## 快速开始

```bash
npm install
npm run dev:mock   # 启动契约 mock 后端（:8080，仅本地开发验证用）
npm run dev        # 启动前端（:5173，需带代理指向后端）
```

对接本地 mock 后端：

```bash
PULSE_API_PROXY=http://localhost:8080 npm run dev
```

对接已部署的真实后端：

```bash
# 方式 A：Vite 代理（同源 Cookie，推荐）
PULSE_API_PROXY=https://pulse.example.com npm run dev

# 方式 B：构建时直连（后端需允许 CORS 凭证）
VITE_API_BASE_URL=https://pulse.example.com npm run build
```

常用命令：

```bash
npm run gen:api    # 从 openapi.yaml 重新生成 TS 类型（升级契约后必须执行）
npm run build      # tsc --noEmit + vite build（含 PWA / Service Worker）
npm run preview    # 预览生产构建（:4173）
npm run icons      # 重新生成 PWA 图标
npm run dev:mock   # 契约 mock 后端
```

登录说明：单用户部署，使用 Authelia OIDC。前端启动时探测 `GET /api/v1/session` 和 `GET /api/v1/auth/info`；未登录时自动跳转 `/api/v1/auth/login`，由后端完成授权码 + PKCE 流程并下发 `pulse_session`（HttpOnly）+ `pulse_csrf` cookie。登出走 `/api/v1/auth/logout`，同时撤销本地会话并触发 Authelia RP-Initiated Logout。开发环境可用 `PULSE_SESSION_TOKEN` 手工建立会话。

---

## 目录结构

```
src/
├── api/                  # 契约层（组件不直接 fetch）
│   ├── generated/api.d.ts  # openapi-typescript 生成，勿手改（npm run gen:api）
│   ├── types.ts           # Message / Channel / ChannelToken / ChannelDestination / Device
│   ├── client.ts          # 统一客户端：Base URL、Cookie 凭证、X-Request-ID、错误封套
│   ├── channels.ts        # 频道 CRUD + 详情（频道/目的地）
│   ├── channelTokens.ts   # 发送令牌：列表/创建/吊销/轮换
│   ├── channelDestinations.ts # 送达目的地：CRUD + 测试
│   ├── messages|devices|push|settings|session|stats|events.ts
│   ├── hooks.ts           # TanStack Query hooks（游标分页 / 乐观更新 / 缓存失效）
│   └── ws.ts              # WS 地址构建（契约假设唯一落脚点）
├── websocket/client.ts   # 协议机：ticket → connected → resume → 回放 → 实时
├── push/                 # Web Push：能力检测 / 订阅流程 / SW 辅助
├── workers/sw.ts         # 自定义 Service Worker：预缓存 + push 通知 + 点击跳转
├── stores/               # session（会话门禁）、inbox（视图状态）、settings（本地偏好）、ui、toasts
├── pages/                # inbox / overview / channels / devices / settings
│   └── channels/         # ChannelsPage / ChannelForm / ChannelDetail / DestinationForm
├── components/           # layout / messages / common / ui
├── i18n/                 # en + zh 双语（键级类型约束，缺译编译报错）
├── app/                  # router、providers（会话门禁 + 事件→缓存失效）
└── styles/               # globals.css —— Design Tokens（浅色/深色）
server/mock-server.mjs    # 契约 mock 后端（仅本地开发）
docs/contracts/           # v2.1 契约 + 修订说明 + 行为断言表
docs/handoff/             # 后端开发/修复任务书（历史资料）
```

---

## 关键设计约束

1. **契约优先**：不发明端点/字段/状态/错误码；类型一律生成；组件不直接 fetch。
2. **REST 权威**：WS 事件只触发缓存失效（天然幂等），由 REST 回源。
3. **sequence 规则**：本地序号只在事件成功应用后推进；按事件 id 幂等去重；空洞合法、不算丢失；`resync_required` / 410 → 全量重同步。
4. **WS 帧顺序**：`connected → resume → resumed → 实时`。
5. **双通道通知**：WebSocket 只管前台实时；Web Push 只管后台系统通知，二者严禁混同。
6. **设置分层**：服务端仅存 theme / default_channel / quiet_hours（多设备同步）；语言、密度、时间格式、"打开即标已读"是纯本地偏好。
7. **状态机**：消息只允许 `unread↔read`、`→archived`、`archived→unread|read`；删除是软删除。
8. **中文界面**：全部 UI 文案双语（zh-CN 默认跟随系统 / English），切换即时生效；`en.ts` 是键的事实源，缺译编译报错。

---

## 已实现

- **频道（v2.0）**：创建时一次配置 slug/名称/描述 + Web Push 开关 + 设备范围（全部/指定）+ Bark/ntfy/Webhook 目的地 + 同时生成发送令牌；频道详情管理令牌（新建/轮换/吊销，明文只展示一次）、目的地（增删改/连通性测试/最低优先级）、Web Push 范围。
- **收件箱**：未读/已读/星标/已归档视图、优先级/频道筛选、搜索、游标分页、收藏/已读/未读/归档/删除（乐观更新 + 失败回滚）、Markdown 正文、JSON Payload 高亮折叠复制。
- **消息详情**：按 id 拉取（通知点击直达）、完整操作、打开即标已读（可关）。
- **回复线程（v2.1）**：消息详情内回复列表与发送，`message.replied` 事件驱动失效；agent 回复会把已读父消息翻回未读。
- **设备 (v2.0)**：注册、重命名、identifier、全局最低优先级、测试推送、撤销；不再配置外部通道。
- **文档/总览**：服务端统计、WS 与 Web Push 状态、最近动态。
- **设置**：服务端设置（主题/默认频道/免打扰时段）+ 本地偏好（语言/密度/时间格式/打开即读）+ 通知权限状态。
- **实时**：契约 WS 协议全流程、断线指数退避重连、多设备状态同步。
- **PWA**：Manifest、自定义 Service Worker（预缓存 + 推送 + 点击跳转）、可安装。
- **双语**：中文/英文即时切换。

## 未验证 / 依赖真实环境

- 真实 VAPID 推送端到端送达（需真实订阅端点与推送服务）
- iOS Safari 真机的 PWA 安装与主屏幕推送
- 长时间运行下的事件保留期裁剪与 410 重同步实测
- lint / 单元测试脚手架尚未搭建（当前仅有 tsc + build + 后端测试）

---

## 升级注意（v1 → v2）

- 删除「来源」页面与按来源筛选；消息详情显示发送令牌 label。
- 设备页不再提供 delivery type/config 与频道订阅矩阵。
- 频道页新增令牌/目的地/Web Push 范围管理。
- `npm run gen:api` 已按 v2.1 契约重新生成；不要手改 `src/api/generated/api.d.ts`。
