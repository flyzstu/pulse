# 手机侧 PWA 优化方案

> 2026-12-02 评估并实施于 `dev` 分支。基线：`vite build`（main）。
> 目标：降低手机首屏成本、补齐 PWA 离线能力、改善移动端实时性与列表体验。

## 基线数据（优化前）

| 产物 | 体积 | gzip |
|---|---|---|
| JS 主包（单 chunk，2532 模块） | 762.9 kB | 233.1 kB |
| CSS | 40.7 kB | 8.2 kB |
| Service Worker | 23.7 kB | 7.9 kB |
| precache 总量 | 10 entries / 792 KiB | — |

## P0 — 首屏体积与离线（已实施）

### 1. 路由代码分割 ✅

- 问题：`src/app/router.tsx` 所有页面静态导入，单包 763 kB；react-markdown、
  5 个 Radix 包、全部页面都在首屏关键路径上。
- 实施：
  - `router.tsx`：Overview / Channels / Devices / Settings 改 `React.lazy`；
    Inbox 保留在入口 chunk（首屏页）。
  - `AppShell.tsx`：`<Outlet>` 包 `<Suspense>`，fallback 为居中 `Spinner`。
  - `InboxPage.tsx`：`MessageDetail`（连带 react-markdown / PayloadViewer）
    lazy 化，新增 `Detail` Suspense 包装组件，4 处调用点统一走 `<Detail>`。
- 说明：所有 lazy chunk 仍被 SW precache（离线可用性不变），收益在首屏
  关键路径缩短与解析/执行耗时，弱网下更快可交互。

### 2. SW 增加 API 运行时缓存 ✅

- 问题：`src/workers/sw.ts` 只有应用壳 precache + 图片 CacheFirst，
  断网时收件箱直接报错，对"通知中枢"是核心能力缺口。
- 实施：`GET /api/v1/*` 走 NetworkFirst（`networkTimeoutSeconds: 3`），
  cache `pulse-api`，ExpirationPlugin maxEntries 120 / 24h。
  排除 `/api/v1/events`（重放页是瞬态数据，不值得占缓存）。
  WS ticket 本就是 POST，天然不受影响。
- 效果：在线永远拿新数据；弱网/断网回落到最近一次同步的响应，收件箱可读。

## P1 — 移动端实时性与列表（已实施）

### 3. 回前台立即重连 WS ✅

- 问题：`src/websocket/client.ts` 只靠 pong 超时 / onclose 触发退避重连
  （最长 30s）。iOS 切后台 socket 被系统杀掉，回前台要等 backoff tick。
- 实施：
  - `RealtimeEngine.bindLifecycle()`：监听 `online` 与 `visibilitychange`
    （仅 visible 时动作），socket 已死且无在途连接则清 timer、`attempt=0`、
    立即 `connect()`。
  - 新增 `connecting` 标志防并发建连（online+visible 同时触发只建一次），
    ticket 在途时 `stop()` 也安全（建连后复查 `closedByUser`）。
  - `providers.tsx`：queries 增加 `staleTime: 30_000`——回前台不再全量
    重发所有 query；新鲜度由 WS resume/replay/resync 保证。

### 4. push 前台抑制 ✅

- 问题：`sw.ts` push handler 无条件 `showNotification`；应用开着时同一条
  消息既进应用（WS）又弹系统通知，重复打扰。
- 实施：`clients.matchAll({ type:"window", includeUncontrolled:true })`
  存在 `focused` 窗口则跳过显示（WS 已实时入库）。

### 5. 列表自动加载 ✅

- 问题：`MessageList.tsx` 的 "load more" 是手动按钮，触屏上每页都要点。
- 实施：哨兵 div + `IntersectionObserver`（`rootMargin: 200px`），
  进入视口自动 `fetchNextPage`；加载中显示 `Spinner`。
  `isFetchingNextPage` 防重复触发。桌面端同样受益，按钮移除。

## P2 — 待办（低优先级，未实施）

- 搜索防抖：`MobileSearchOverlay` 每按键即发一次请求，建议 250–300ms debounce。
- 返回列表恢复滚动位置：mobile 详情是覆盖式路由，返回时列表重挂载、
  滚动回顶；可在 store 存 scrollTop 恢复。
- 无效动态导入告警：`push/service.ts`、`websocket/client.ts` 的动态 import
  被别处静态 import 抵消（`INEFFECTIVE_DYNAMIC_IMPORT`），改静态即可。
- 更新提示式刷新：当前检测到新版本立即 reload，会打断正在阅读的用户；
  可改为 toast 提示 + 用户点击刷新（权衡：现实现简单可靠）。

## 已确认无需动的部分

SW 更新流程（skipWaiting + 单次 reload + 每小时/回前台 check）、
`h-dvh` / safe-area / `interactive-widget=resizes-content`、44px 触控目标、
maskable 图标、iOS 安装引导（SettingsPage / OverviewPage）、
WS 指数退避 + jitter + pong 超时 —— 均已达标。

## 对抗评审修复（CorrectnessAttack + SecurityAttack，第二轮）

| # | 发现 | 修复 |
|---|------|------|
| 1 | WS `onclose` 无条件清 `this.socket`：旧 socket 关闭（回前台 pong 超时 kill）与唤醒重连竞态时抹掉新连接引用，状态显示 connected 但实际死链 | 仅 `this.socket === socket` 时清理引用与 ping/pong timer；`current \|\| this.socket === null` 才置 disconnected + 重连（`client.ts`） |
| 2 | connect 的 ticket 请求无 fetch 超时，黑洞网络下挂起远超退避上限 | ticket 阶段 15s watchdog + `connectGeneration` 代次守卫，被取代的迟到结果直接丢弃；`cleanup()` 递增代次（`client.ts`） |
| 3 | lazy chunk 加载失败 → react-router 默认错误页替换整棵树，iOS standalone 无恢复路径 | 根路由 `errorElement`（`RouteErrorFallback`，重试即整页刷新拉新 chunk）；详情 pane 另有 `DetailErrorBoundary` 局部兜底（`router.tsx` / `InboxPage.tsx`） |
| 4 | `pulse-api` 缓存含消息正文，登出/401 后在共享设备驻留 24h | `purgeUserData()`：删 `pulse-api`/`pulse-images` + `queryClient.clear()`；401 handler 与登出两条路径（OIDC 硬跳转前 await，token 路径 finally）均调用（`session.ts`） |
| 5 | push 前台抑制只看 `focused`：WS 已死的窗口 ≤30s 退避内吞通知零送达 | 各 tab 经 `postMessage` 上报实时 WS 状态（`providers.tsx`），SW 按来源 tab `focused && realtimeByClient.get(id)===true` 才抑制（`sw.ts`） |
| 6 | 缓存路由不校验 origin；`/api/v1/session` 可被缓存（离线重载伪造登录壳）；`?q=` 搜索词入盘缓存并冲刷 LRU | matcher 加同源校验、排除 `/api/v1/session`、排除带 `q` 参数的请求（`sw.ts`） |
| 7 | 列表哨兵：`isError` 渲染 ErrorState 卸载哨兵，恢复后 effect 不重跑 → 自动翻页死亡 | effect deps 加 `query.isError`，错误态重挂哨兵（`MessageList.tsx`） |
| 8 | 服务端违约（has_more=true + 空页）时哨兵无限循环打接口 | `loadedRef` 快照对比，空页置 `exhaustedRef`，筛选变化时重置（`MessageList.tsx`） |

## 验证

- `npm run build`（tsc --noEmit + vite build）通过，chunk 按路由拆分。
- 建议真机回归：断网打开收件箱（读缓存）、切后台 1 分钟回前台（秒重连）、
  应用前台时触发推送（不弹系统通知）、列表滚动到底自动翻页、
  登出后 DevTools → Application → Cache Storage 应无 pulse-api/pulse-images。
