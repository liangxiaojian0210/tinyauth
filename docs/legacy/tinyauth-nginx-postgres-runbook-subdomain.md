# Tinyauth 接入操作手册（Nginx + PostgreSQL）

> ⚠️ **归档文档（子域名模式）**：本文描述的是 `auth.example.com` + `app.example.com` 两个子域名的旧方案，**不适用于当前「单域名 + `/sso`」环境**。
> 当前部署指南：[../build-and-deploy-guide.md](../build-and-deploy-guide.md)

> 适用对象：已有服务通过 Nginx 转发、当前没有登录鉴权，希望用 Tinyauth 增加统一登录。
>
> 本文基于仓库当前代码（`main` 分支）整理，所有配置项均可在代码中找到对应实现。
> 文中域名、端口、路径为示例，请替换为你自己的值。

---

## 0. 先读：用户名和密码存储在哪里

本地用户名/密码现在存储在 Tinyauth 数据库的 `users` 表中：

| 数据 | 存储位置 |
|---|---|
| 本地用户名 | PostgreSQL `users.username` |
| 本地密码 | PostgreSQL `users.password_hash`（bcrypt 哈希，不存明文） |
| TOTP 密钥 | PostgreSQL `users.totp_secret` |
| 显示名 / 邮箱 / OIDC 属性 | PostgreSQL `users.attributes`（JSON 文本） |
| 账号禁用标记 | PostgreSQL `users.disabled` |
| 登录会话 | PostgreSQL `sessions` 表 |
| OIDC 会话 / 授权同意 | PostgreSQL `oidc_sessions`、`oidc_consents` 表 |

说明：

- `auth.users` / `auth.usersFile` / `auth.userAttributes` 已被忽略；启动时如果检测到这些配置会打印警告；
- 用户由运维通过 SQL 直接维护，修改后**无需重启**，下次请求即生效；
- 数据库中包含密码哈希与 TOTP 密钥，必须限制访问并纳入备份。

> 这是本 fork 的定制行为，与上游「数据库不存储运行必需数据」的设计不同，请勿提交上游。

---

## 1. 目标架构

```
浏览器
  │  HTTPS
  ▼
Nginx ──────────────────────────────────────────────┐
  │  ① 每个请求先发内部子请求                         │
  │     /_tinyauth → Tinyauth /api/auth/nginx        │
  │        ├─ 200：放行，携带 Remote-* 头             │
  │        ├─ 401：跳转 Tinyauth 登录页               │
  │        └─ 403：跳转未授权页                       │
  │  ② 放行后转发到业务服务                           │
  ▼                                                  │
业务服务（无鉴权，零改动）                             │
                                                     │
Tinyauth ── PostgreSQL（users + sessions + OIDC 状态）──┘
```

关键前提：

1. Nginx 能访问 Tinyauth（本文默认同机，`127.0.0.1:3000`）；
2. `auth.example.com` 与 `app.example.com` 属于**同一父域** `example.com`；
3. 全站 HTTPS；
4. Tinyauth **不直接暴露公网**，只允许 Nginx/内网访问。

---

## 2. 前置条件检查

开始前逐项确认：

- [ ] 业务域名：`app.example.com`
- [ ] Tinyauth 域名：`auth.example.com`
- [ ] 两者同属 `example.com`
- [ ] 已有可用的 TLS 证书（覆盖两个域名，或各自证书）
- [ ] Nginx 已安装且可 reload
- [ ] 已安装 Docker 与 Docker Compose v2（或准备使用二进制部署，见附录 B）
- [ ] 可用的 PostgreSQL（本文用 Compose 内置实例；也可用现有实例）
- [ ] 确认业务服务端口，例如 `127.0.0.1:8080`

---

## 3. 目录与变量约定

在部署目录下创建以下结构：

```text
deploy/
├── docker-compose.yml
├── .env
└── nginx/
    └── tinyauth.conf
```

本文统一使用以下占位符：

| 占位符 | 含义 | 示例 |
|---|---|---|
| `example.com` | 你的主域名 | `example.com` |
| `auth.example.com` | Tinyauth 访问地址 | `auth.example.com` |
| `app.example.com` | 被保护的业务域名 | `app.example.com` |
| `127.0.0.1:3000` | Tinyauth 监听地址 | `127.0.0.1:3000` |
| `127.0.0.1:8080` | 业务服务地址 | `127.0.0.1:8080` |

---

## 4. 步骤一：生成并写入用户

### 4.1 生成密码哈希

使用官方镜像的 CLI（无需先启动服务）：

```bash
docker run --rm -it ghcr.io/tinyauthapp/tinyauth:v5 user create --interactive
```

按提示输入用户名和密码，CLI 会直接输出一条可直接执行的 SQL，例如：

```sql
INSERT INTO users (username, password_hash, totp_secret, attributes, disabled)
VALUES ('alice', '$2a$10$xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx', '', '{}', false);
```

注意：

- `password_hash` 是 **bcrypt 哈希**，不是明文密码；
- 用户名不要包含 `:`；
- 生产环境建议固定镜像版本号，不要长期使用 `v5` 浮动标签。

### 4.2 写入数据库

```bash
docker compose exec postgres psql -U tinyauth -d tinyauth <<'SQL'
INSERT INTO users (username, password_hash, totp_secret, attributes, disabled)
VALUES ('alice', '$2a$10$替换为上一步的哈希', '', '{}', false);
SQL
```

写入后即可登录，无需重启 Tinyauth。

### 4.3（可选）为用户启用 TOTP

```bash
docker run --rm -it ghcr.io/tinyauthapp/tinyauth:v5 totp generate --interactive
```

在提示 `Current user (username:hash)` 时输入该用户的 `用户名:哈希`，然后：

1. 用认证器 App 扫描终端中的二维码；
2. CLI 会输出一条 `UPDATE users SET totp_secret = ...`，直接执行：

```bash
docker compose exec postgres psql -U tinyauth -d tinyauth <<'SQL'
UPDATE users SET totp_secret = 'BASE32TOTPSECRET' WHERE username = 'alice';
SQL
```

### 4.4 用户表字段

| 字段 | 说明 |
|---|---|
| `username` | 主键，精确匹配、区分大小写 |
| `password_hash` | bcrypt 哈希 |
| `totp_secret` | Base32 TOTP 密钥；空字符串表示未启用 |
| `attributes` | JSON 文本，可写 `{"name":"Alice","email":"alice@example.com"}` |
| `disabled` | `true` 时禁止登录，已有会话在下一次请求失效 |

---

## 5. 步骤二：准备 PostgreSQL

### 5.1 使用 Compose 内置 PostgreSQL（推荐起步）

无需手动建库：通过 `POSTGRES_DB` / `POSTGRES_USER` / `POSTGRES_PASSWORD` 自动创建，用户即数据库所有者，具备建表权限。

生成一个 URL 安全的口令（避免 `@ : / ?` 破坏连接串）：

```bash
openssl rand -hex 32
```

### 5.2 使用已有的 PostgreSQL

执行：

```sql
CREATE USER tinyauth WITH PASSWORD '替换为强密码';
CREATE DATABASE tinyauth OWNER tinyauth;
```

说明：

- Tinyauth 启动时会自动执行迁移，需要建表权限；
- 数据库保存用户、会话与 OIDC 状态，必须纳入备份；丢失后用户需要重新创建；
- 建议连接串启用 TLS（`sslmode=require`），内网同机或同 Docker 网络可用 `sslmode=disable`。

迁移成功后会存在以下表：

```text
users
sessions
oidc_sessions
oidc_consents
schema_migrations
```

---

## 6. 步骤三：部署 Tinyauth

### 6.1 创建 `.env`

```bash
cat > deploy/.env <<'EOF'
POSTGRES_PASSWORD=替换为上一步生成的强密码
EOF

chmod 600 deploy/.env
```

### 6.2 创建 `docker-compose.yml`

```yaml
services:
  postgres:
    image: postgres:17-alpine
    restart: unless-stopped
    environment:
      POSTGRES_DB: tinyauth
      POSTGRES_USER: tinyauth
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?请设置 POSTGRES_PASSWORD}
    volumes:
      - pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U tinyauth -d tinyauth"]
      interval: 5s
      timeout: 5s
      retries: 10

  tinyauth:
    image: ghcr.io/tinyauthapp/tinyauth:v5
    restart: unless-stopped
    depends_on:
      postgres:
        condition: service_healthy
    environment:
      # 必填：Tinyauth 的外部访问地址，必须与浏览器地址一致
      TINYAUTH_APPURL: https://auth.example.com

      # 数据库：驱动为 postgres，path 是连接串（不是文件路径）
      TINYAUTH_DATABASE_DRIVER: postgres
      TINYAUTH_DATABASE_PATH: postgres://tinyauth:${POSTGRES_PASSWORD}@postgres:5432/tinyauth?sslmode=disable

      # HTTPS 环境必须开启
      TINYAUTH_AUTH_SECURECOOKIE: "true"

      # 新部署建议关闭基于用户名的 legacy OIDC sub
      TINYAUTH_OIDC_LEGACYSUBENABLED: "false"

      # 记录登录成功/失败/登出
      TINYAUTH_LOG_STREAMS_AUDIT_ENABLED: "true"

      # 关闭匿名心跳（可选）
      # TINYAUTH_ANALYTICS_ENABLED: "false"

      # 仅在需要 IP ACL 时配置：Nginx 的源地址或 Docker 网段
      # TINYAUTH_AUTH_TRUSTEDPROXIES: 172.16.0.0/12

    # 只监听本机，供同机 Nginx 访问；不要直接暴露公网
    ports:
      - "127.0.0.1:3000:3000"

volumes:
  pgdata:
```

如果 Nginx 也在 Docker 中：

- 让 Nginx 与 Tinyauth 加入同一网络；
- 去掉 `ports`，Nginx 中用 `proxy_pass http://tinyauth:3000`；
- 注意 Nginx 启动时解析一次服务名，Tinyauth 重建后 IP 变化时可能需要 reload Nginx。

### 6.3 启动

```bash
cd deploy
docker compose up -d
docker compose ps
docker compose logs -f tinyauth
```

启动成功的日志应包含类似：

```text
Starting Tinyauth version: ...
Starting server on http://0.0.0.0:3000
```

### 6.4 验证配置解析（建议）

在正式启动前，可以用内置的 `config` 子命令打印最终解析后的配置，确认环境变量名和值都生效：

```bash
cd deploy
docker compose run --rm tinyauth config
```

重点检查：

- `appUrl` 是否为 `https://auth.example.com`
- `database.driver` 是否为 `postgres`
- `database.path` 是否指向正确的数据库
- 如果配置中还有 `auth.users` / `auth.usersFile`，启动日志会提示它们已被忽略

如果某项没有出现或值不对，说明环境变量名拼写有误。

### 6.5 检查数据库迁移

```bash
docker compose exec postgres psql -U tinyauth -d tinyauth -c '\dt'
```

确认存在：

```text
users
sessions
oidc_sessions
oidc_consents
schema_migrations
```

### 6.6 健康检查

```bash
curl -fsS http://127.0.0.1:3000/api/healthz
```

返回 2xx 即正常。

> 注意：Tinyauth 的 HTTP 端口只应让 Nginx/内网访问。若用 `ports: "3000:3000"` 暴露到公网，任何人都能直接访问认证端点。

---

## 7. 步骤四：配置 Nginx

以下配置默认 **Nginx 与 Tinyauth/业务服务同机**，因此 upstream 使用 `127.0.0.1`。

### 7.1 Tinyauth 自身的 server 块

```nginx
# /etc/nginx/conf.d/tinyauth.conf

server {
    listen 443 ssl;
    http2 on;   # nginx < 1.25.1 请改为 listen 443 ssl http2;

    server_name auth.example.com;

    ssl_certificate     /etc/nginx/certs/example.com.pem;
    ssl_certificate_key /etc/nginx/certs/example.com.key;

    location / {
        proxy_pass http://127.0.0.1:3000;

        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

### 7.2 受保护业务的 server 块

```nginx
server {
    listen 443 ssl;
    http2 on;

    server_name app.example.com;

    ssl_certificate     /etc/nginx/certs/example.com.pem;
    ssl_certificate_key /etc/nginx/certs/example.com.key;

    location / {
        # ① 每个请求先向 Tinyauth 做鉴权子请求
        auth_request /_tinyauth;

        # ② 取出 Tinyauth 返回的身份头与跳转地址
        auth_request_set $tinyauth_user     $upstream_http_remote_user;
        auth_request_set $tinyauth_name     $upstream_http_remote_name;
        auth_request_set $tinyauth_email    $upstream_http_remote_email;
        auth_request_set $tinyauth_groups   $upstream_http_remote_groups;
        auth_request_set $tinyauth_sub      $upstream_http_remote_sub;
        auth_request_set $tinyauth_location $upstream_http_x_tinyauth_location;

        # ③ 传给业务服务；空值不会传递，同时覆盖客户端伪造的同名头
        proxy_set_header Remote-User   $tinyauth_user;
        proxy_set_header Remote-Name   $tinyauth_name;
        proxy_set_header Remote-Email  $tinyauth_email;
        proxy_set_header Remote-Groups $tinyauth_groups;
        proxy_set_header Remote-Sub    $tinyauth_sub;

        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # ④ 转发到你的业务服务
        proxy_pass http://127.0.0.1:8080;
    }

    # ⑤ 鉴权子请求端点，客户端不可直接访问
    location = /_tinyauth {
        internal;

        proxy_pass http://127.0.0.1:3000/api/auth/nginx;

        # Tinyauth 的 nginx 模式依赖此头识别原始请求
        proxy_set_header X-Original-URL    $scheme://$http_host$request_uri;
        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        proxy_pass_request_body off;
        proxy_set_header Content-Length "";
    }

    # ⑥ Tinyauth 在 nginx 模式下返回 401/403 JSON + X-Tinyauth-Location
    #    这里把它转换成 302，让浏览器去登录页
    error_page 401 403 = @tinyauth_login;
    location @tinyauth_login {
        return 302 $tinyauth_location;
    }
}
```

### 7.3 需要免认证的路径

Nginx 按最长前缀匹配，把免认证路径单独写在不含 `auth_request` 的 location 中，放在 `/` 之前：

```nginx
# 示例：健康检查、静态资源、Webhook 回调等
location ^~ /healthz {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
}
```

如果只想对某些**正则路径**免认证，也可以在 Tinyauth 的 ACL 中用 `apps.<name>.path.allow` 配置（见第 9 节）。

### 7.4 检查并 reload

```bash
sudo nginx -t
sudo systemctl reload nginx
```

如果 `nginx -t` 报 `unknown directive "http2"`，说明版本较旧，把 `http2 on;` 删除，并将 `listen 443 ssl;` 改为 `listen 443 ssl http2;`。

---

## 8. 步骤五：验证接入

按顺序执行，每一步通过后再进行下一步。

### 8.1 验证 Tinyauth 子请求端点

```bash
curl -sS -D - -o /dev/null \
  -H 'X-Original-URL: https://app.example.com/' \
  http://127.0.0.1:3000/api/auth/nginx
```

预期：

```http
HTTP/1.1 401 Unauthorized
X-Tinyauth-Location: https://auth.example.com/login?redirect_uri=...&login_for=app
```

如果返回 400，通常是 `X-Original-URL` 缺失或格式不对；如果返回 500，查看 Tinyauth 日志。

### 8.2 验证浏览器跳转

```bash
curl -sS -D - -o /dev/null https://app.example.com/
```

预期返回 `302`，`Location` 指向 `https://auth.example.com/login?...`。

### 8.3 完整登录流程

1. 浏览器打开 `https://app.example.com/`；
2. 自动跳转 `https://auth.example.com/login?...`；
3. 使用 `users` 表中的账号登录（启用 TOTP 的用户会进入验证码页）；
4. 登录成功后跳回原地址；
5. 业务页面正常打开。

### 8.4 验证用户与会话已写入 PostgreSQL

```bash
docker compose exec postgres psql -U tinyauth -d tinyauth \
  -c "SELECT username, disabled FROM users;"

docker compose exec postgres psql -U tinyauth -d tinyauth \
  -c "SELECT username, provider, totp_pending, expiry FROM sessions;"
```

应能看到创建的用户，以及刚登录产生的会话。

### 8.5 验证身份头已传给业务服务

临时把业务 upstream 换成 `traefik/whoami` 或观察应用日志，确认收到：

```text
Remote-User: alice
Remote-Name: Alice
Remote-Email: alice@example.com
```

如果没有收到，检查 Nginx 中 `auth_request_set` 与 `proxy_set_header Remote-*` 是否书写正确。

---

## 9. 步骤六（可选）：访问控制

### 9.1 默认行为

不配置任何 ACL 时：

- 未登录：跳转登录页；
- 已登录：允许访问；
- 默认 ACL 策略为 `allow`。

这已经满足「给无鉴权服务加一道登录」。

### 9.2 配置按用户/路径/IP 限制

静态 ACL 需要通过 YAML 配置文件提供（环境变量不适合表达嵌套的 `apps` 结构）。

**如果决定使用配置文件，建议把 Tinyauth 的配置统一迁移到 YAML，避免环境变量与文件混用造成覆盖混乱。**

创建 `deploy/config.yaml`：

```yaml
appUrl: https://auth.example.com

database:
  driver: postgres
  path: postgres://tinyauth:替换为强密码@postgres:5432/tinyauth?sslmode=disable

auth:
  secureCookie: true
  subdomainsEnabled: true
  loginMaxRetries: 3
  loginTimeout: 300
  acls:
    policy: allow            # allow：默认放行；deny：默认拒绝，需显式允许

oidc:
  legacySubEnabled: false

log:
  streams:
    audit:
      enabled: true

apps:
  myapp:
    config:
      domain: app.example.com
    users:
      allow: alice,bob        # 逗号分隔，支持过滤规则
      # block: charlie
    # oauth:
    #   groups: admins
    # ldap:
    #   groups: cn=admins,ou=groups,dc=example,dc=com
    # ip:
    #   allow: 192.168.1.0/24
    #   block: 10.0.0.0/8
    #   bypass: 10.10.10.10
    path:
      allow: ^/public/        # 匹配的路径完全跳过认证
      # block: ^/admin/       # 仅对这些路径启用认证
    response:
      headers:
        - "X-Authenticated-By: tinyauth"
```

对应的 Compose 调整：

```yaml
  tinyauth:
    command: ["--configfile", "/app/config.yaml"]
    volumes:
      - ./config.yaml:/app/config.yaml:ro
    # 删除 environment 中与 config.yaml 重复的配置项，
    # 只保留不适合写进文件的敏感值（如数据库连接串）
```

ACL 语义速查（来自 `internal/service/access_controls_rules.go`）：

| 配置 | 行为 |
|---|---|
| `policy: allow` | 未明确拒绝则放行 |
| `policy: deny` | 未明确允许则拒绝 |
| `users.allow` | 仅列出的用户可访问 |
| `users.block` | 列出的用户被拒绝 |
| `path.allow` | 匹配的路径**跳过认证** |
| `path.block` | 只对匹配的路径启用认证 |
| `ip.bypass` | 匹配的 IP 跳过认证（需配置 `trustedProxies`） |
| `ip.allow` / `ip.block` | IP 白/黑名单（需配置 `trustedProxies`） |

---

## 10. 日常运维

### 10.1 新增用户

先用 CLI 生成哈希（命令会直接输出一条 `INSERT` 语句）：

```bash
docker run --rm -it ghcr.io/tinyauthapp/tinyauth:v5 user create --interactive
```

然后在数据库中执行它输出的 SQL，或手工执行：

```sql
INSERT INTO users (username, password_hash, totp_secret, attributes, disabled)
VALUES ('alice', '$2a$10$...', '', '{}', false);
```

### 10.2 重置密码

先用 `tinyauth user create` 生成新哈希，然后：

```sql
UPDATE users SET password_hash = '$2a$10$...' WHERE username = 'alice';
```

### 10.3 禁用 / 启用 / 删除用户

```sql
UPDATE users SET disabled = true  WHERE username = 'alice';
UPDATE users SET disabled = false WHERE username = 'alice';
DELETE FROM users WHERE username = 'alice';
```

禁用或删除后，该用户已有会话会在下一次请求时失效，无需重启 Tinyauth。

### 10.4 备份

- **必须备份**：PostgreSQL（用户、会话、OIDC 状态）、`docker-compose.yml`、`.env`、`config.yaml`；
- 数据库包含密码哈希与 TOTP 密钥，备份文件应按敏感数据保护：

```bash
docker compose exec postgres pg_dump -U tinyauth tinyauth > tinyauth_backup.sql
```

### 10.5 升级 Tinyauth

```bash
# 修改 docker-compose.yml 中的镜像版本
docker compose pull tinyauth
docker compose up -d tinyauth
docker compose logs -f tinyauth
```

升级时数据库迁移会自动执行。升级前建议备份数据库。

### 10.6 轮换数据库密码

```sql
ALTER USER tinyauth WITH PASSWORD '新密码';
```

同步更新 `.env` 中的 `POSTGRES_PASSWORD`，然后：

```bash
docker compose up -d
```

---

## 11. 故障排查

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 一直 302 到登录页，登录后仍循环 | Cookie 未生效 | 检查是否 HTTPS、`secureCookie` 与协议是否匹配、`auth.example.com` 与 `app.example.com` 是否同父域 |
| 子请求返回 400 | `X-Original-URL` 缺失或格式错误 | 确认格式为 `$scheme://$http_host$request_uri` |
| 登录后跳 `/error` | 域名不在 cookie domain 下；或 ACL 解析失败 | 查看 Tinyauth 日志中的 `domain does not match cookie domain` |
| 直接显示 401 JSON 而不是登录页 | 缺少 `error_page` / `auth_request_set` | 检查 `X-Tinyauth-Location` 是否被取到 |
| 502 Bad Gateway | Nginx 无法访问 Tinyauth | 检查 upstream 地址、容器网络、服务是否启动 |
| 登录成功但业务侧拿不到 `Remote-User` | 未转发身份头 | 检查 `auth_request_set` 与 `proxy_set_header` |
| 登录返回 401，但用户看起来存在 | `users` 表中没有该用户、`disabled=true`，或哈希不匹配 | 用 SQL 检查 `users` 表；确认 bcrypt 哈希完整 |
| 启动日志出现 `Local users from auth.users/auth.usersFile/userAttributes are ignored` | 配置中仍有旧用户 | 删除 `auth.users` / `auth.usersFile` / `auth.userAttributes`，改用 `users` 表 |
| 启动失败：`failed to migrate database` | 数据库权限不足 | 确认数据库/用户已创建，且有建表权限 |
| 日志出现 `Trusted proxies are not configured` | 未配置 `trustedProxies` | 若使用 IP ACL，配置该值；否则可忽略 |
| 登录失败且被锁定 | 默认 3 次失败锁 5 分钟 | 等待或调整 `loginMaxRetries` / `loginTimeout` |

常用排障命令：

```bash
docker compose logs --tail=200 tinyauth
docker compose exec postgres psql -U tinyauth -d tinyauth -c "SELECT * FROM sessions;"
curl -sS -D - -o /dev/null -H 'X-Original-URL: https://app.example.com/' \
  http://127.0.0.1:3000/api/auth/nginx
sudo nginx -t
```

---

## 12. 上线前安全清单

- [ ] `auth.example.com` 与业务域名均为 HTTPS
- [ ] `TINYAUTH_AUTH_SECURECOOKIE=true`
- [ ] Tinyauth 的 3000 端口未直接暴露公网（仅 `127.0.0.1` 或内部网络）
- [ ] 数据库访问权限已收紧（包含密码哈希与 TOTP 密钥）
- [ ] 已确认 `auth.users` / `auth.usersFile` 为空或已删除
- [ ] 数据库密码使用强随机值，连接串按需启用 TLS
- [ ] 使用 IP ACL 时已配置 `TINYAUTH_AUTH_TRUSTEDPROXIES`
- [ ] 使用 OIDC 时已关闭 `legacySubEnabled`
- [ ] 已开启审计日志（`log.streams.audit.enabled=true`）
- [ ] 已知悉：会话 Cookie 对整个父域共享，所有子域必须可信
- [ ] 数据库已纳入备份
- [ ] 固定 Tinyauth 镜像版本，不使用浮动标签
- [ ] 验证了回滚流程（删除 `auth_request` 并 reload 即可恢复原状）

---

## 附录 A：最终文件清单

```text
deploy/
├── docker-compose.yml          # Tinyauth + PostgreSQL
├── .env                        # POSTGRES_PASSWORD
├── config.yaml                 # 可选：仅在使用 ACL 时需要
└── nginx/
    └── tinyauth.conf           # auth + app 两个 server 块
```

Nginx 配置通常放到 `/etc/nginx/conf.d/tinyauth.conf`，或拆分成两个文件。

---

## 附录 B：不使用 Docker 的部署方式

1. 从 Release 下载对应架构的 `tinyauth` 二进制，或本地 `make binary`；
2. 准备配置文件 `config.yaml`（参考第 9.2 节，数据库指向现有 PostgreSQL）；
3. 启动：

```bash
./tinyauth --configfile /etc/tinyauth/config.yaml
```

4. systemd 示例：

```ini
[Unit]
Description=Tinyauth
After=network.target postgresql.service

[Service]
User=tinyauth
ExecStart=/usr/local/bin/tinyauth --configfile /etc/tinyauth/config.yaml
Restart=on-failure
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
```

5. Nginx 配置与 Docker 方式完全相同，只需确保 `proxy_pass` 指向 `127.0.0.1:3000`。

---

## 附录 C：回滚

如果接入后需要临时恢复原状：

1. 在业务 `server` 的 `location /` 中删除 `auth_request /_tinyauth;` 及相关 `auth_request_set`；
2. 保留其余配置；
3. 执行：

```bash
sudo nginx -t && sudo systemctl reload nginx
```

业务服务立即恢复为无鉴权状态。Tinyauth 容器可以保留运行，不影响业务。