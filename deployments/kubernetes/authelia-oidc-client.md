# Authelia OIDC client for Pulse

Pulse 使用 Authelia 作为 OIDC IdP。下面是在现有 Authelia 4.39 部署里新增 `pulse` 客户端的步骤。

## 1. 生成客户端密钥

在 Authelia Pod 里生成一个随机密码和 PBKDF2 哈希：

```bash
kubectl -n authelia exec deploy/authelia -- \
  authelia crypto hash generate pbkdf2 \
  --variant sha512 --random --random.length 72
```

输出：

```text
Random Password: <plaintext>   # 填到 pulse-secrets 的 oidc-client-secret
Digest: $pbkdf2-sha512$...     # 填到 Authelia 的 client_secret
```

不要把明文写进 Git 或提交到仓库。

## 2. 在 Authelia 配置里新增 client

Authelia 的配置在 `authelia` namespace 的 Secret `authelia-config`，键 `configuration.yml`。在 `identity_providers.oidc.clients` 下追加：

```yaml
identity_providers:
  oidc:
    clients:
      - client_id: pulse
        client_name: Pulse
        client_secret: '$pbkdf2-sha512$...'
        public: false
        authorization_policy: two_factor
        require_pkce: true
        pkce_challenge_method: S256
        redirect_uris:
          - https://pulse.fly97.fun:8443/api/v1/auth/callback
        post_logout_redirect_uris:
          - https://pulse.fly97.fun:8443/
        scopes:
          - openid
          - profile
          - email
          - groups
        response_types:
          - code
        grant_types:
          - authorization_code
        token_endpoint_auth_method: client_secret_basic
        userinfo_signed_response_alg: none
        consent_mode: pre-configured
        pre_configured_consent_duration: 1 week
```

说明：

- `authorization_policy` 建议 `two_factor`；如果该用户尚未配置第二因子，先改成 `one_factor`。
- `redirect_uris` 必须和 `PULSE_OIDC_REDIRECT_URL` 逐字符一致。
- **当前 Authelia 4.39.20 不接受 `post_logout_redirect_uris`**，配置会直接报 `configuration key not expected` 并拒绝启动；因此不要写这个字段。该版本也没有 `end_session_endpoint`，Pulse 会退化为只清理本地会话（不触发 IdP 单点登出）。
- 本环境公网入口带端口（Traefik 只暴露 8443），所以 issuer、redirect URI、Pulse 访问地址都必须带 `:8443`。
- `client_secret` 使用哈希，`$` 必须用单引号包住。

更新 Secret 后重启：

```bash
kubectl -n authelia rollout restart deploy/authelia
kubectl -n authelia logs deploy/authelia --tail=100
```

## 3. 把明文密钥和允许用户放进 pulse-secrets

```bash
kubectl -n default patch secret pulse-secrets \
  --type merge \
  -p '{"stringData":{"oidc-client-secret":"<plaintext>","allowed-user":"you@example.com"}}'
```

`allowed-user` 可填 Authelia 的 `sub`、`preferred_username` 或 `email`；不设置则任何 Authelia 已认证用户都能进入单用户 Pulse。建议设置。

## 4. 验证

```bash
# issuer 必须是 https://sso.fly97.fun:8443
curl -s https://sso.fly97.fun:8443/.well-known/openid-configuration \
  | jq '{issuer,authorization_endpoint,token_endpoint,jwks_uri,end_session_endpoint}'

# Pulse 启动后应返回 oidc 模式
curl -s https://pulse.fly97.fun:8443/api/v1/auth/info | jq .
```

浏览器访问 `https://pulse.fly97.fun:8443/`，应自动跳转 Authelia；登录后回到 Pulse 并建立 `pulse_session`。

## 5. 回滚

- 从 Authelia 配置删除 `pulse` client 并重启。
- 删除 `pulse-secrets` 中的 `oidc-client-secret`。
- 回滚 Pulse 到上一个镜像/manifest。
