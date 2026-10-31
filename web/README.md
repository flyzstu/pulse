# Pulse — Personal Notification Hub

Quiet. Clear. Intelligent.

Pulse 是一个面向个人用户的统一消息推送与管理中心。Web / PWA 前端严格基于 `docs/contracts/pulse-contract-v1`（OpenAPI 3.1 + WebSocket JSON Schema）实现，通过 Session Cookie 对接真实后端。

- **REST 是唯一权威数据源**；WebSocket 只做实时通知与事件推送，前端收到事件后失效对应缓存并回源 REST。
- 已读状态全局共享（跨设备），本地不保存任何消息状态副本。

---

## 快速开始

```bash
npm install
npm run dev:mock   # 启动契约 mock 后端（:8080，仅本地开发验证用）
npm run dev        # 启动前端（:5173，需带代理指向后端）
```

对接本地 mock：

```bash
PULSE_API_PROXY=http://localhost:8080 npm run dev
```

对接已部署的 Pulse 后端：

```bash
# 方式 A：Vite 代理（同源 Cookie，推荐）
PULSE_API_PROXY=https://pulse.example.com npm run dev

# 方式 B：直连（后端需允许 CORS 凭证）
VITE_API_BASE_URL=https://pulse.example.com npm run build
```

其他命令：

```bash
npm run gen:api    # 从 openapi.yaml 重新生成 TS 类型（升级契约后必须执行）
npm run build      # tsc --noEmit + vite build（含 PWA / Service Worker）
npm run preview    # 预览生产构建
npm run icons      # 重新生成 PWA 图标
```

登录：契约未定义登录端点（单用户部署，会话由部署方建立）。前端启动时 `GET /api/v1/session` 探测；未登录时展示"需要登录"引导屏。本地验证可直接种 `pulse_session` cookie（mock 服务端接受任意值）。

---

## 架构与目录

```
src/
├── api/                  # 契约层（UI 组件不直接 fetch）
│   ├── generated/api.d.ts  # openapi-typescript 生成，勿手改（npm run gen:api）
│   ├── types.ts           # Message/Source/Channel/Device/Settings 等资源类型
│   ├── client.ts          # 统一客户端：Base URL、Cookie 凭证、X-Request-ID、
│   │                      #   错误封套→PulseApiError(401/403/404/409/410/422/429/500)、
│   │                      #   401→全局未登录态、Retry-After
│   ├── session|stats|messages|sources|channels|devices|push|settings|events.ts
│   ├── hooks.ts           # TanStack Query hooks（游标分页/乐观更新/缓存失效）
│   └── ws.ts              # WS URL 构建（契约 gap 假设的唯一落脚点）
├── websocket/client.ts   # WS 协议机：ticket→connected→resume→replay→resumed→live，
│                         #   sequence 只进不退、事件 id 幂等、指数退避重连、resync
├── push/                 # Web Push：能力检测、订阅流程（VAPID→subscribe→upsert）
├── workers/sw.ts         # 自定义 Service Worker：预缓存 + push 通知 + 点击跳转
├── stores/               # session（会话门禁）、inbox（视图状态）、settings（本地偏好）、ui、toasts
├── pages/                # inbox / overview / sources / channels / devices / settings
├── components/           # layout / messages / common / ui
├── i18n/                 # en/zh 双语（键级类型约束）
└── app/                  # router、providers（会话门禁 + 事件→缓存失效绑定）
server/mock-server.mjs    # 契约 mock 后端（仅本地开发）
docs/contracts/           # 冻结的 v1 契约
```

---

## 前后端行为约定（实现要点）

- **会话**：HttpOnly `pulse_session` cookie 自动携带（`credentials: include`）。所有变更请求带 `X-Requested-With: Pulse`（契约要求 CSRF 防护但未定机制，见"假设与契约缺口"）。任何 401 会把全局切到未登录屏。
- **游标分页**：`useInfiniteQuery`，opaque cursor 原样回传，`has_more/next_cursor` 驱动"加载更多"；筛选条件变化即换 cursor 集。
- **状态转换**：UI 只提供合法转换（unread↔read、→archived、archived→unread/read），PATCH 乐观更新 + 失败回滚 + 409 错误提示。
- **全局已读**：标记已读走 `PATCH /messages/{id}`；其他设备通过 WS `message.*` 事件触发本端缓存失效，从 REST 拉到最新状态。
- **sequence 规则**：本地 `pulse.last_sequence` 只在事件成功应用后推进（节流持久化）；重复事件按 event id 幂等跳过；空洞不算丢失；`server.resumed.has_more=true` 时用 `GET /events (after, through]` 续拉；`server.resync_required` / 410 → 全量 REST 失效重同步。
- **WS 认证**：`POST /api/v1/ws-ticket`（单次 30s 有效）→ `?ticket=` 连接；断线重连自动取新票。
- **Web Push**：与 WebSocket 严格分工。订阅链路：注册设备（installation_id 持久化）→ GET VAPID 公钥 → `pushManager.subscribe` → `POST /push/subscriptions { device_id, subscription }`。Service Worker 收到 push 展示通知，点击聚焦/打开窗口并跳转对应消息。

---

## 假设与契约缺口（未擅改契约，需与后端确认）

1. **WS 端点路径**：契约只定义了 ticket 签发，未定义 WS URL。前端统一假设 `wss(s)://<origin>/api/v1/ws?ticket=<ticket>`，唯一实现位于 `src/api/ws.ts`。
2. **CSRF 机制**：契约要求状态变更需 CSRF 防护但未定方案，前端对全部变更请求发送 `X-Requested-With: Pulse`；若后端采用 token 方案，只需改 `src/api/client.ts`。
3. **Push payload 格式**：通知体格式是服务端实现细节，契约未定义。SW 里做了防御性解析（`message_id`/`title`/`body`），缺失时降级为通用通知，点击跳转收件箱。
4. **登录端点**：契约无登录/注册接口，前端只探测会话状态。
5. **消息列表无 `status=unread,read` 多值或 `exclude_archived`**：视图按契约单状态过滤设计（未读/已读/星标/已归档），不做跨状态混合查询。
6. **`POST /messages` 使用 SourceApiKey**（不属于仪表盘会话）：前端无"发送测试消息"入口，Settings 的 API 分支改为集成说明并指向 Sources 页获取密钥。

---

## 已实现

- **Inbox**：未读/已读/星标/已归档视图（契约 status/starred 参数）、Priority/Channel/Source 筛选（channel=slug、source=UUID）、搜索（q ≤200）、收藏/已读/未读/归档/删除（合法转换 + 乐观更新）、游标分页加载更多、消息摘要/来源/频道名/优先级点/时间/未读星标状态、Markdown 正文、JSON Payload 高亮折叠复制
- **Message Detail**：按 id 拉取（通知点击直达）、完整操作、读取即标记（本地偏好可关）
- **Sources**：列表（类型/启停/key_prefix 掩码/最近活跃）、创建（一次性明文 key 展示+复制）、编辑、启停、轮换密钥（一次性展示）、软删除说明
- **Channels**（新页）：列表/创建（slug 正则校验）/编辑/删除（409 in-use 明确提示）
- **Devices**：本机自动注册（installation_id）、设备列表（平台/最近活跃）、撤销设备、每设备推送订阅计数
- **Settings**：服务端设置（theme/default_channel/push_enabled/quiet_hours 时段+时区）+ 本地偏好（语言/密度/时间格式/打开即读，明确标注仅本浏览器）、通知权限状态、本机推送订阅/退订
- **Overview**：服务端 stats 计数、WS/Push 状态、最近动态
- **Realtime**：契约 WS 协议全流程、事件→缓存失效、指数退避重连、多设备状态同步
- **PWA**：Manifest、自定义 Service Worker（预缓存+图片缓存+push+点击跳转）、可安装、安全上下文/iOS 主屏幕要求提示
- **i18n**：中英双语即时切换
- **布局**：桌面三栏 / 平板双栏 / 移动单列+底部 5 Tab，Safe Area

## 需要真实后端联调的事项

- VAPID 公钥真实值与 push 服务端（mock 不发真实推送）
- 长连接重连在真实网络下的调参（当前 1s→30s 指数退避 + 抖动）
- `server.resync_required` 的真实触发路径（mock 内存不淘汰历史）
