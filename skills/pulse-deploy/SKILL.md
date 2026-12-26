---
name: pulse-deploy
description: >-
  One-click deploy, build, and verify a self-hosted Pulse notification hub
  (Go backend + embedded React PWA + PostgreSQL) using Docker Compose, Docker,
  or Kubernetes. Use when an AI agent is asked to deploy Pulse, set up Pulse
  from scratch, generate Pulse secrets/VAPID keys, build the single-image
  container, or configure OIDC/FCM/reverse proxy for Pulse.
---

# Pulse 一键部署与构建指南（AI Agent Skill）

本 Skill 指导 AI Agent 在目标主机上**从零一键部署、构建并验证 Pulse 服务端**（Go 单进程 + 内嵌 React PWA + PostgreSQL）。

---

## 1. 环境预检

先检查所需工具是否就绪：

```bash
command -v docker && docker compose version
command -v openssl
```

- 仅需 Docker + Docker Compose 即可完成全套构建与部署（无需宿主机安装 Go 或 Node.js）。
- 若需本地源码编译或跑单测，额外检查 `go version`（Go 1.26+）和 `node -v`（Node 20+）。

---

## 2. 一键 Docker Compose 部署（推荐）

### 步骤 1：生成 `.env` 密钥与最小可用配置

**安全要求**：严禁将 `.env` 提交到 Git，严禁在终端日志中明文回显私钥。

```bash
set -euo pipefail
if [ ! -f .env ]; then
  cp .env.example .env
  chmod 600 .env
fi

ENC_KEY="$(openssl rand -hex 32)"
SESSION_TOK="$(openssl rand -hex 24)"

# 仅在对应字段为空时写入随机密钥（幂等，不覆盖已有配置）
set_if_empty() {
  local key="$1" val="$2"
  if grep -qE "^${key}=$" .env; then
    sed -i.bak "s|^${key}=$|${key}=${val}|" .env && rm -f .env.bak
  elif ! grep -qE "^${key}=" .env; then
    printf '%s=%s\n' "$key" "$val" >> .env
  fi
}

set_if_empty "PULSE_DATA_ENCRYPTION_KEY" "$ENC_KEY"
set_if_empty "PULSE_SESSION_TOKEN" "$SESSION_TOK"
```

### 步骤 2：（可选）启用浏览器 Web Push（VAPID）

如果用户需要浏览器 / PWA 推送，生成 VAPID 公私钥并写入 `.env`：

```bash
# 需要 Node.js / npx
npx --yes web-push generate-vapid-keys --json
```

将返回的 `publicKey` / `privateKey` 分别写入 `.env` 的 `PULSE_VAPID_PUBLIC_KEY` 和 `PULSE_VAPID_PRIVATE_KEY`，并设置 `PULSE_VAPID_SUBJECT=mailto:<你的邮箱>`。

### 步骤 3：构建并启动服务

```bash
docker compose up -d --build
```

### 步骤 4：健康检查与验证

```bash
# 等待服务就绪（返回 200 OK）
for i in $(seq 1 30); do
  if curl -fsS http://127.0.0.1:${PULSE_PORT:-8080}/readyz >/dev/null 2>&1; then
    echo "Pulse is ready"
    break
  fi
  sleep 2
done
curl -fsS http://127.0.0.1:${PULSE_PORT:-8080}/healthz
```

部署完成后告知用户：
1. 访问地址：`http://<host>:${PULSE_PORT:-8080}`（生产请挂 HTTPS 反向代理）。
2. 登录方式：使用 `.env` 中的 `PULSE_SESSION_TOKEN` 登录 Web 后台（提示用户自行从 `.env` 查看，不要在聊天里直接明文泄露，除非用户明确要求）。

---

## 3. 生产环境增强配置（按需启用）

### 3.1 反向代理要点（HTTPS + WebSocket）
- 必须启用 **HTTPS**（Web Push 与 Service Worker 硬性要求）。
- `/api/v1/ws` 必须支持 WebSocket 升级（`Upgrade` / `Connection`），建议 `proxy_read_timeout >= 180s`。
- 若挂了前置网关鉴权（如 Authelia / Authentik `forwardAuth`），必须放行：
  - `/api/*`（机器客户端使用 Bearer Token 鉴权）
  - `/icons/icon-192.png`、`/icons/badge-96.png`（锁屏通知图标）

### 3.2 启用 OIDC 登录（替代静态 Session Token）
在 `.env` 或 Kubernetes Secret 中配置：
- `PULSE_OIDC_ISSUER`（如 `https://sso.example.com`）
- `PULSE_OIDC_CLIENT_ID`
- `PULSE_OIDC_CLIENT_SECRET`
- `PULSE_OIDC_REDIRECT_URL`（如 `https://pulse.example.com/api/v1/auth/callback`）
- `PULSE_ALLOWED_USER`（可选，限制允许登录的账号）

### 3.3 启用 Android FCM 推送（HTTP v1）
在 `.env` 或容器挂载中同时配置（缺一不可）：
- `PULSE_FCM_PROJECT_ID=<your-firebase-project-id>`
- `PULSE_FCM_CREDENTIALS_FILE=/path/to/firebase-service-account.json`（只读挂载，权限 `0440`）

### 3.4 Kubernetes 部署
直接以 `deployments/kubernetes/example.yaml` 为模板：
1. 替换镜像地址、`pulse.example.com` 域名、OIDC/FCM 配置；
2. 创建 `pulse-secrets`（`database-url`、`data-encryption-key`、`vapid-public-key`、`vapid-private-key`、`allowed-origins`、`oidc-client-secret`）及可选 `pulse-fcm` Secret；
3. `kubectl apply -f <your-manifest.yaml>` 并检查 `kubectl rollout status deploy/pulse`。

---

## 4. 源码构建与测试

```bash
# 仅构建单镜像（自动多阶段编译 web/ 并嵌入 Go 二进制）
docker build -t pulse:local .

# 运行 Go 单元测试
go test ./...

# 构建前端静态产物
cd web && npm ci && npm run build
```

---

## 5. Agent 安全红线

1. **严禁**将 `.env`、VAPID 私钥、Firebase 服务账号 JSON 或 `PULSE_SESSION_TOKEN` 提交进 Git。
2. **严禁**覆盖用户已有的 `.env` 密钥（特别是 `PULSE_DATA_ENCRYPTION_KEY`，变更会导致已加密存储的推送订阅无法解密）。
3. 变更生产 Kubernetes Deployment 前，先确认 `kubectl config current-context` 并在需要时请用户确认。
