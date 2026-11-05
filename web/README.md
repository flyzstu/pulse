# Pulse — 个人通知中心（Web / PWA 前端）

> 安静。清晰。智能。（Quiet. Clear. Intelligent.）

Pulse 是一个面向个人用户的统一消息推送与管理中心：来自 HTTP API、WebSocket、Agent、系统事件、Kubernetes、Redis、GitHub 等来源的消息，在这里统一接收、查看和管理。

本仓库是 Pulse 的 Web / PWA 前端，**契约优先**实现——全部接口行为严格遵循 `docs/contracts/pulse-contract-v1/`（OpenAPI 3.1 + WebSocket JSON Schema，v0.2.0），通过 Session Cookie 对接真实 Go 后端。

两条铁律：

- **REST 是唯一权威数据源**；WebSocket 只做实时通知，前端收到事件后仅失效缓存并回源 REST。
- **读状态全局共享**：已读/归档/星标全部在服务端，本地不保存任何消息状态副本。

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

登录说明：单用户部署，契约未定义登录端点。前端启动时探测 `GET /api/v1/session`，未登录会显示引导屏；后端通过环境变量 `PULSE_SESSION_TOKEN` 注入会话，浏览器将该值设为 `pulse_session` cookie 即完成登录。

---

## 目录结构

```
src/
├── api/                  # 契约层（组件不直接 fetch）
│   ├── generated/api.d.ts  # openapi-typescript 生成，勿手改（npm run gen:api）
│   ├── types.ts           # Message / Source / Channel / Device / Settings 等资源类型
│   ├── client.ts          # 统一客户端：Base URL、Cookie 凭证、X-Request-ID、错误封套
│   ├── messages|sources|channels|devices|push|settings|session|stats|events.ts
│   ├── hooks.ts           # TanStack Query hooks（游标分页 / 乐观更新 / 缓存失效）
│   └── ws.ts              # WS 地址构建（契约假设唯一落脚点）
├── websocket/client.ts   # 协议机：ticket → connected → subscribe/resume → 回放 → 实时
├── push/                 # Web Push：能力检测 / 订阅流程 / SW 辅助
├── workers/sw.ts         # 自定义 Service Worker：预缓存 + push 通知 + 点击跳转
├── stores/               # session（会话门禁）、inbox（视图状态）、settings（本地偏好）、ui、toasts
├── pages/                # inbox / overview / sources / channels / devices / settings
├── components/           # layout / messages / common / ui
├── i18n/                 # en + zh 双语（键级类型约束，缺译编译报错）
├── app/                  # router、providers（会话门禁 + 事件→缓存失效）
└── styles/               # globals.css —— Design Tokens（浅色/深色）
server/mock-server.mjs    # 契约 mock 后端（仅本地开发）
docs/contracts/           # v1.2 契约 + 修订说明 + 行为断言表
docs/handoff/             # 后端开发/修复任务书
```

---

## 关键设计约束

1. **契约优先**：不发明端点/字段/状态/错误码；类型一律生成；组件不直接 fetch。
2. **REST 权威**：WS 事件只触发缓存失效（天然幂等），由 REST 回源。
3. **sequence 规则**：本地序号只在事件成功应用后推进；按事件 id 幂等去重；空洞合法、不算丢失；`resync_required` / 410 → 全量重同步。
4. **WS 帧顺序**：`connected → subscribe → subscribed → resume → resumed`——不要 resume 后立刻 subscribe（后端会取消进行中的回放）。
5. **双通道通知**：WebSocket 只管前台实时；Web Push 只管后台系统通知，二者严禁混同。推送体格式见 `push-payload-v1.schema.json`（`message_id` 必填，通知点击跳转对应消息）。
6. **设置分层**：服务端仅存 theme / default_channel / push_enabled / quiet_hours（多设备同步）；语言、密度、时间格式、"打开即标已读"是纯本地偏好，界面明确标注。
7. **状态机**：消息只允许 `unread↔read`、`→archived`、`archived→unread|read`；删除是软删除，与归档不同。
8. **中文界面**：全部 UI 文案双语（zh-CN 默认跟随系统 / English），切换即时生效；`en.ts` 是键的事实源，缺译编译报错。

---

## 当前状态与前后端联调

后端（Go）已独立开发出第一版，已完成一轮契约符合性审计（真实 PostgreSQL + 全量测试 + 现场请求验证），结论：**高度符合**。审计产物：

- `docs/handoff/backend-fix-prompt.md` —— 待后端修复的任务书：
  1. 推送 payload 补 `message_id` / `channel`（通知点击跳转依赖，必修）
  2. `client.resume` 进行中收到 `client.subscribe` 会取消回放（丢事件边界，必修）
  3. `PULSE_ALLOWED_ORIGINS` 环境变量（开发代理场景的 Origin 白名单，建议）
- 前端待适配三项（等后端修复合入后执行，改动均为小改动）：
  1. CSRF 切换为双提交 cookie：读 `pulse_csrf` → 变更请求带 `X-CSRF-Token`（替换现用的 `X-Requested-With`）
  2. WS 帧顺序按上面第 4 条调整
  3. 契约文档同步后端实际方案（错误码 `unauthorized` / `csrf_failed`、ticket TTL 60s、会话 env 注入）

### 假设与契约缺口（v1.1 已收敛，残留待确认）

| 事项 | 约定 |
|---|---|
| WS 端点 | `GET /api/v1/ws?ticket=<ticket>`（契约 x-realtime 扩展，FROZEN） |
| CSRF | 双提交 cookie `pulse_csrf` + `X-CSRF-Token` + Origin 同源；缺失 → 400 `csrf_failed`（已按后端实际改写） |
| Push payload | 见 `push-payload-v1.schema.json`；未知字段忽略；缺失字段降级通用通知 |
| 登录 | 无登录端点，会话由部署建立（`PULSE_SESSION_TOKEN`） |
| 事件保留期 | 建议 ≥1000 条或 ≥24h，超出返回 410（数值待后端定） |

---

## 已实现

- **收件箱**：未读/已读/星标/已归档视图、优先级/频道/来源筛选、搜索、游标分页加载更多、收藏/已读/未读/归档/删除（乐观更新 + 失败回滚）、Markdown 正文、JSON Payload 高亮折叠复制
- **消息详情**：按 id 拉取（通知点击直达）、完整操作、打开即标已读（可关）
- **来源**：创建（一次性明文密钥展示+复制）/ 编辑 / 启停 / 密钥轮换 / 软删除
- **频道**：列表 / 创建（slug 校验）/ 编辑 / 删除（占用 409 明确提示）
- **设备 (v0.2.0)**：开箱自动分配趣味名称与唯一 identifier（防覆盖）、设备重命名、独立通知渠道绑定（Web Push / Bark / Webhook / All Channels）、单设备对多频道订阅管理与最低优先级阈值过滤、列表（平台/最近活跃/订阅计数）、撤销设备
- **推送通道 (v0.2.0)**：设置页新增公共推送通道管理（Bark 关键强提醒、ntfy 主题广播、自定义 Webhook）、优先级与频道多选绑定、一键连通性测试并捕获远端报错
- **快捷直达**：在来源管理页和频道管理页支持一键直达对应过滤的收件箱消息列表
- **总览**：服务端统计、WS 与 Web Push 状态、最近动态
- **设置**：服务端设置（主题/默认频道/推送开关/免打扰时段）+ 本地偏好（语言/密度/时间格式/打开即读）+ 通知权限状态
- **实时**：契约 WS 协议全流程、断线指数退避重连、多设备状态同步
- **PWA**：Manifest、自定义 Service Worker（预缓存 + 推送 + 点击跳转）、可安装
- **双语**：中文/英文即时切换

## 未验证 / 依赖真实环境

- 真实 VAPID 推送端到端送达（需真实订阅端点与推送服务）
- iOS Safari 真机的 PWA 安装与主屏幕推送
- 长时间运行下的事件保留期裁剪与 410 重同步实测
- lint / 单元测试脚手架尚未搭建（当前仅有 tsc + build + 后端测试）
