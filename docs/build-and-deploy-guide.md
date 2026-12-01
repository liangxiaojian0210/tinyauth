# Tinyauth 构建与部署指导（全容器 + 现有 Nginx）

> **你的场景**：服务器通过域名访问暴露端口，该端口后面是一个 **Nginx 容器**，Nginx 再把请求转发给业务容器。所有服务都用 Docker 部署。
>
> **目标**：不修改业务服务代码，只在现有 Nginx 上增加登录鉴权；Tinyauth 负责登录，用户存储在 PostgreSQL。
>
> 本文按这个场景编写。宿主机直接安装 Nginx 的方案见附录 C。

---

## 0. 先理解改造点

Tinyauth **不是反向代理**，它只回答“这个请求是否允许访问”。请求仍然由你的 Nginx 转发：

```text
浏览器
  │ https://app.example.com
  ▼
宿主机端口（例如 443）
  ▼
现有 Nginx 容器
  ├── 每个请求先向 Tinyauth 发内部子请求：
  │     http://tinyauth:3000/api/auth/nginx
  │       ├─ 200 → 放行
  │       ├─ 401 → 跳转登录页
  │       └─ 403 → 跳转未授权页
  └── 放行后转发给业务容器：http://your-app:8080
```

因此需要满足：

1. **Nginx 容器与 Tinyauth 容器在同一个 Docker 网络**，Nginx 能用 `tinyauth:3000` 访问 Tinyauth；
2. 业务容器也在 Nginx 能访问的网络上（通常原本就满足）；
3. `auth.example.com` 与 `app.example.com` 属于同一父域，且都走 HTTPS；
4. Tinyauth 和 PostgreSQL **不需要**发布端口到宿主机。

---

## 0.1 单域名 + 单端口：两种可用形态

如果只有一个对外 hostname 和一个端口，有两种方式：

1. **子域名形态**（如果 IT 能增加一条 DNS 记录）：`auth.example.com` + `app.example.com`，共用 443，Nginx 按 `server_name` 分流。本文第 1–9 节按这个形态编写。
2. **子路径形态**（不能增加任何子域名）：业务保持在 `/app1/`、`/app2/`，Tinyauth 部署在 `/sso/`，使用 `TINYAUTH_BASE_PATH=/sso`。见 0.2。

### 子域名形态

- `auth.example.com` 和 `app.example.com` 的 DNS 都指向同一台服务器；
- 防火墙/端口映射只把 443 映射到 Nginx 容器；
- Nginx 在**同一个** `listen 443 ssl` 上通过 `server_name` 区分两个站点；
- Tinyauth 和 PostgreSQL 不发布任何端口，Nginx 通过 Docker 网络访问 `tinyauth:3000`。

证书必须覆盖两个域名：使用 SAN 证书，或 `*.example.com` 泛域名证书。

如果对外 HTTPS 端口不是 443（例如 8443）：

- Nginx 改为 `listen 8443 ssl;`；
- `TINYAUTH_APPURL=https://auth.example.com:8443`（Tinyauth 会保留端口）；
- 浏览器访问 `https://auth.example.com:8443`。

## 0.2 子路径形态（`/sso`，本 fork 支持）

适用于：**只有一个 hostname、一个对外端口，不能增加子域名，业务也必须保持在原路径**。

- `TINYAUTH_APPURL` 只填 origin，例如 `https://example.com`；
- `TINYAUTH_BASE_PATH=/sso`；
- 业务服务保持在 `/app1/`、`/app2/` 等路径；
- Nginx 把 `/sso/` 剥掉前缀后转发给 `tinyauth:3000`；
- Tinyauth 返回的 index.html 会注入 `<base href="/sso/">` 和内联 `window.__TINYAUTH_BASE_PATH__`；
- 登录、Cookie、ForwardAuth、PostgreSQL 用户和 TOTP 都正常工作。

限制：

- OIDC Provider 模式在 base path 下不支持，配置了 `oidc.clients` 会启动报错；
- OAuth 登录按钮未纳入本次验证，配置了 `oauth.providers` 会启动告警；
- `/sso` 必须未被业务占用。

参考配置：

- `deploy/nginx/tinyauth.sso.conf`
- `deploy/nginx/tinyauth-auth.inc`

验证重点：

1. `https://example.com/sso/login` 能打开登录页；
2. 页面资源和 API 请求都在 `/sso/assets/...`、`/sso/api/...`；
3. `/app1/`、`/app2/` 未登录时跳转 `/sso/login`，登录后正常访问；
4. `TINYAUTH_BASE_PATH` 为空时，根路径行为与改造前一致。

---

## 1. 目标架构

```text
                    ┌──────────────── Docker 网络：TINYAUTH_NETWORK ────────────────┐
                    │                                                              │
浏览器 ── HTTPS ──► 宿主机端口 ──► 现有 Nginx 容器 ──► 业务容器 your-app:8080          │
                    │        │                                                     │
                    │        └── 子请求 ──► tinyauth:3000/api/auth/nginx            │
                    │                                                              │
                    │  Tinyauth 容器 ──► PostgreSQL（仅 Tinyauth 可访问的独立网络）  │
                    │       │                                                      │
                    │       └── users / sessions / oidc_sessions / oidc_consents   │
                    └──────────────────────────────────────────────────────────────┘
```

Tinyauth 容器同时加入两个网络：

- `proxy`（外部网络，即你现有 Nginx 所在的网络）；
- `tinyauth`（本 compose 内部网络，只有 PostgreSQL 和 Tinyauth）。

PostgreSQL 只加入内部网络，不暴露给 Nginx 或其他容器。

---

## 2. 先确认现有环境

开始前需要找到 5 个值。下面的命令在**宿主机**执行。

### 2.1 找到 Nginx 容器

```bash
docker ps --format 'table {{.Names}}\t{{.Image}}\t{{.Ports}}'
```

记录 Nginx 容器名，例如 `my-nginx`。

### 2.2 找到 Nginx 所在的 Docker 网络

```bash
docker inspect <nginx-container> \
  --format '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{"\n"}}{{end}}'
```

记录一个**用户自定义网络**名称，例如 `myproject_default` 或 `web`。最好选择 **Nginx 和业务容器都在**的那个网络，这样 Nginx 能同时解析 `tinyauth` 和 `your-app`。

> 如果这里只有 `bridge`，说明 Nginx 没在用户自定义网络上，容器名无法被 DNS 解析。
> 需要创建一个网络并把 Nginx 和业务容器接进去：
>
> ```bash
> docker network create tinyauth-net
> docker network connect tinyauth-net <nginx-container>
> docker network connect tinyauth-net <app-container>
> ```
>
> 之后使用 `TINYAUTH_NETWORK=tinyauth-net`。

### 2.3 找到业务容器名和端口

```bash
docker inspect <app-container> \
  --format '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{"\n"}}{{end}}'
docker inspect <app-container> --format '{{range $k,$v := .NetworkSettings.Ports}}{{$k}} -> {{$v}}{{"\n"}}{{end}}'
```

记录业务容器名和它监听的端口，例如 `your-app:8080`。业务容器必须与 Nginx 在同一个可解析的网络；如果不在，用 `docker network connect <network> <app-container>` 接入。

### 2.4 找到 Nginx 配置文件的位置

```bash
docker inspect <nginx-container> \
  --format '{{range .Mounts}}{{.Source}} -> {{.Destination}}{{"\n"}}{{end}}'
```

如果配置是 bind mount，直接编辑宿主机上的源文件。
如果配置是打进镜像的，建议改成 bind mount；临时修改可以用 `docker cp`，但容器重建后会丢失。

查看当前生效的 server 块：

```bash
docker exec <nginx-container> nginx -T 2>/dev/null | grep -n "server_name"
```

### 2.5 确认域名和证书

记录：

| 值 | 示例 |
|---|---|
| Tinyauth 域名 | `auth.example.com` |
| 业务域名 | `app.example.com` |
| 证书在 Nginx 容器内的路径 | `/etc/nginx/certs/example.com.pem` |

两个域名必须同父域（例如都属于 `example.com`），否则 Cookie 无法共享，ForwardAuth 不适用。

---

## 3. 构建镜像

在仓库根目录执行：

```bash
docker build \
  -t tinyauth:local \
  -f Dockerfile \
  --build-arg VERSION=local \
  --build-arg COMMIT_HASH="$(git rev-parse --short HEAD)" \
  --build-arg BUILD_TIMESTAMP="$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  --build-arg BUILD_TAGS=nomsgpack \
  --build-arg LDFLAGS="-s -w" \
  .
```

这个 Dockerfile 会：

1. 构建 React 前端；
2. 构建 Go 二进制，并把前端产物嵌入；
3. 生成包含 `users` 表迁移的运行镜像。

验证：

```bash
docker run --rm tinyauth:local version
```

### 3.1 多架构构建（可选）

```bash
docker buildx create --name tinyauth-builder --use

docker buildx build \
  --platform linux/amd64,linux/arm64 \
  -t registry.example.com/tinyauth:local \
  --build-arg VERSION=local \
  --build-arg COMMIT_HASH="$(git rev-parse --short HEAD)" \
  --build-arg BUILD_TIMESTAMP="$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  --build-arg BUILD_TAGS=nomsgpack \
  --build-arg LDFLAGS="-s -w" \
  --push \
  .
```

### 3.2 构建参数

| 参数 | 作用 | 建议值 |
|---|---|---|
| `VERSION` | 版本号 | `local` 或 Git tag |
| `COMMIT_HASH` | 提交哈希 | `git rev-parse --short HEAD` |
| `BUILD_TIMESTAMP` | 构建时间 | UTC 时间 |
| `BUILD_TAGS` | Go build tags | `nomsgpack` |
| `LDFLAGS` | 链接参数 | `-s -w` |

---

## 4. 部署 Tinyauth 和 PostgreSQL

使用已经准备好的 [deploy/docker-compose.tinyauth.yml](../deploy/docker-compose.tinyauth.yml)。

### 4.1 准备 `.env`

```bash
cd deploy
cp env.example .env
chmod 600 .env
```

编辑 `deploy/.env`：

```dotenv
# 用 openssl rand -hex 32 生成
POSTGRES_PASSWORD=替换为强随机密码

TINYAUTH_APPURL=https://auth.example.com

# 本节是子域名模式：必须为空/未设置
TINYAUTH_BASE_PATH=

# 第 2.2 步找到的网络名
TINYAUTH_NETWORK=myproject_default
```

> 使用十六进制密码，避免 `@ : / ?` 破坏 PostgreSQL 连接串。

### 4.2 启动

```bash
cd deploy
docker compose -f docker-compose.tinyauth.yml up -d --build
docker compose -f docker-compose.tinyauth.yml logs -f tinyauth
```

启动时行为：

- 自动执行数据库迁移，创建 `users`、`sessions`、`oidc_sessions`、`oidc_consents`；
- Tinyauth 加入 `TINYAUTH_NETWORK` 指定的外部网络；
- 不发布任何端口到宿主机。

### 4.3 验证迁移

```bash
docker compose -f docker-compose.tinyauth.yml exec postgres \
  psql -U tinyauth -d tinyauth -c '\dt'
```

应看到：

```text
users
sessions
oidc_sessions
oidc_consents
schema_migrations
```

### 4.4 验证 Nginx 能访问 Tinyauth

从 Nginx 容器内请求健康检查：

```bash
docker exec <nginx-container> wget -qO- http://tinyauth:3000/api/healthz
```

能返回 2xx/JSON 即说明网络和 DNS 正常。如果请求失败，说明两个容器不在同一网络，检查 `TINYAUTH_NETWORK`。

---

## 5. 创建第一个用户

用镜像里的 CLI 生成密码哈希和 SQL：

```bash
cd deploy
docker compose -f docker-compose.tinyauth.yml run --rm tinyauth user create --interactive
```

输出示例：

```sql
INSERT INTO users (username, password_hash, totp_secret, attributes, disabled)
VALUES ('alice', '$2a$10$...', '', '{}', false);
```

在数据库中执行：

```bash
docker compose -f docker-compose.tinyauth.yml exec postgres \
  psql -U tinyauth -d tinyauth
```

粘贴上面的 SQL。写入后**无需重启** Tinyauth，下一次登录即可使用。

可选：启用 TOTP：

```bash
docker compose -f docker-compose.tinyauth.yml run --rm tinyauth totp generate --interactive
# 输入 alice:$2a$10$...
# 执行输出中的 UPDATE users SET totp_secret = ...
```

---

## 6. 修改现有 Nginx

### 6.1 需要新增/修改的内容

对于**业务域名** `app.example.com` 的 server 块：

1. 在需要保护的位置加 `auth_request /_tinyauth;`
2. 取出身份头和跳转地址；
3. 把身份头转发给业务容器；
4. 增加内部子请求 location `/_tinyauth`；
5. 增加 `error_page`，把 Tinyauth 的 401/403 转成 302 登录跳转。

对于 **Tinyauth 域名** `auth.example.com`：

- 新增一个 server 块，反代到 `http://tinyauth:3000`。

### 6.2 业务 server 块需要加入的配置

如果你已经有 `app.example.com` 的配置，保留原有内容，加入以下片段：

```nginx
server {
    # ... 你原有的 listen / ssl / server_name / 证书配置 ...

    location / {
        auth_request /_tinyauth;

        auth_request_set $tinyauth_user     $upstream_http_remote_user;
        auth_request_set $tinyauth_name     $upstream_http_remote_name;
        auth_request_set $tinyauth_email    $upstream_http_remote_email;
        auth_request_set $tinyauth_groups   $upstream_http_remote_groups;
        auth_request_set $tinyauth_sub      $upstream_http_remote_sub;
        auth_request_set $tinyauth_location $upstream_http_x_tinyauth_location;

        proxy_set_header Remote-User   $tinyauth_user;
        proxy_set_header Remote-Name   $tinyauth_name;
        proxy_set_header Remote-Email  $tinyauth_email;
        proxy_set_header Remote-Groups $tinyauth_groups;
        proxy_set_header Remote-Sub    $tinyauth_sub;

        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # 你原有的业务上游，把容器名和端口换成实际的
        proxy_pass http://your-app:8080;
    }

    location = /_tinyauth {
        internal;

        proxy_pass http://tinyauth:3000/api/auth/nginx;

        proxy_set_header X-Original-URL    $scheme://$http_host$request_uri;
        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        proxy_pass_request_body off;
        proxy_set_header Content-Length "";
    }

    error_page 401 403 = @tinyauth_login;
    location @tinyauth_login {
        return 302 $tinyauth_location;
    }
}
```

> 如果 TLS 在 Nginx **之前**终止（例如云负载均衡），`$scheme` 会是 `http`。此时用 `$http_x_forwarded_proto` 代替 `$scheme` 构造 `X-Original-URL`，并确保上游传递 `X-Forwarded-Proto`。

### 6.3 Tinyauth 域名的 server 块

如果现有 Nginx 里还没有 `auth.example.com`，新增：

```nginx
server {
    listen 443 ssl;
    http2 on;   # nginx < 1.25.1 请改为 listen 443 ssl http2;

    server_name auth.example.com;

    ssl_certificate     /etc/nginx/certs/example.com.pem;
    ssl_certificate_key /etc/nginx/certs/example.com.key;

    location / {
        proxy_pass http://tinyauth:3000;

        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

完整参考配置： [deploy/nginx/tinyauth.container.conf](../deploy/nginx/tinyauth.container.conf)。

### 6.4 注意多个 location

`auth_request` 只对声明它的 location 生效。如果你的 app 还有额外的 `location`（静态资源、WebSocket、API 等），需要：

- 每个需要保护的位置都加 `auth_request /_tinyauth;` 和对应的 `auth_request_set`；或
- 把所有受保护路径收敛到一个公共的 `location /`；或
- 使用 `include` 把公共片段复用到多个 location。

不需要登录的路径（健康检查、Webhook）单独放在不带 `auth_request` 的 location 中。

### 6.5 让配置生效

如果配置是 bind mount：

```bash
docker exec <nginx-container> nginx -t
docker exec <nginx-container> nginx -s reload
```

如果是 compose 管理：

```bash
docker compose -f <your-nginx-compose.yml> restart nginx
```

如果配置是打进镜像的，建议改成 bind mount 后再 reload；临时修改可以用 `docker cp` 把文件复制进去，但容器重建后会丢失。

---

## 7. 验证

### 7.1 子请求验证

从 Nginx 容器内直接请求 Tinyauth：

```bash
docker exec <nginx-container> \
  wget -S -O /dev/null \
  --header='X-Original-URL: https://app.example.com/' \
  http://tinyauth:3000/api/auth/nginx
```

预期返回：

```http
HTTP/1.1 401 Unauthorized
X-Tinyauth-Location: https://auth.example.com/login?redirect_uri=...&login_for=app
```

也可以临时用 curl 容器（与 Nginx 在同一网络）：

```bash
docker run --rm --network "$TINYAUTH_NETWORK" curlimages/curl \
  -sS -D - -o /dev/null \
  -H 'X-Original-URL: https://app.example.com/' \
  http://tinyauth:3000/api/auth/nginx
```

### 7.2 浏览器验证

1. 打开 `https://app.example.com/`；
2. 应跳转到 `https://auth.example.com/login?...`；
3. 用第 5 步创建的用户登录；
4. 登录成功后跳回业务页面。

### 7.3 身份头验证

业务服务如需用户信息，可读取 Nginx 传入：

```text
Remote-User
Remote-Name
Remote-Email
Remote-Groups
Remote-Sub
```

可以用一个临时 `traefik/whoami` 容器替换业务上游来验证，确认这些头存在。

---

## 8. 日常运维

以下命令在 `deploy/` 目录执行。

### 8.1 日志与健康检查

```bash
docker compose -f docker-compose.tinyauth.yml logs -f tinyauth
docker compose -f docker-compose.tinyauth.yml ps
```

### 8.2 备份与恢复

数据库包含用户、密码哈希、TOTP 密钥和会话：

```bash
# 备份
docker compose -f docker-compose.tinyauth.yml exec postgres \
  pg_dump -U tinyauth tinyauth > tinyauth_backup.sql

# 恢复（先停止 Tinyauth，避免写入）
docker compose -f docker-compose.tinyauth.yml stop tinyauth
docker compose -f docker-compose.tinyauth.yml exec -T postgres \
  psql -U tinyauth -d tinyauth < tinyauth_backup.sql
docker compose -f docker-compose.tinyauth.yml start tinyauth
```

### 8.3 升级与重建

```bash
cd deploy
docker compose -f docker-compose.tinyauth.yml up -d --build
docker exec <nginx-container> nginx -s reload   # 避免 DNS 缓存导致 502
```

迁移会自动执行。

### 8.4 用户管理（SQL）

新增：

```sql
INSERT INTO users (username, password_hash, totp_secret, attributes, disabled)
VALUES ('alice', '$2a$10$...', '', '{}', false);
```

修改密码（先用 `user create` 生成新哈希）：

```sql
UPDATE users SET password_hash = '$2a$10$...' WHERE username = 'alice';
```

禁用 / 启用：

```sql
UPDATE users SET disabled = true  WHERE username = 'alice';
UPDATE users SET disabled = false WHERE username = 'alice';
```

删除：

```sql
DELETE FROM users WHERE username = 'alice';
```

修改立即生效；禁用或删除后，已有会话在下一次请求失效。

### 8.5 回滚

1. 切回上一个可用提交，重新构建并启动：

```bash
git checkout <上一个提交>
cd deploy
docker compose -f docker-compose.tinyauth.yml up -d --build
docker exec <nginx-container> nginx -s reload
```

2. 本次迁移只新增 `users` 表；旧版本不会读取它，保留不影响运行。
3. 如果旧版本依赖配置用户，需要把 `auth.users` 加回去。

---

## 9. 故障排查

| 现象 | 可能原因 | 处理 |
|---|---|---|
| Nginx 报 502 | Nginx 与 Tinyauth 不在同一网络，或 DNS 缓存 | `docker exec <nginx> wget -qO- http://tinyauth:3000/api/healthz`；`nginx -s reload` |
| 子请求 404 | `proxy_pass` 路径错误 | 确认是 `http://tinyauth:3000/api/auth/nginx` |
| 子请求 400 | `X-Original-URL` 缺失或格式错 | 必须是 `$scheme://$http_host$request_uri` |
| 登录后一直跳登录页 | Cookie 未生效 | 确认 HTTPS、`SECURECOOKIE=true`、两个域名同父域 |
| 登录后跳 `/error` | 域名不在 cookie domain 下 | 查看 Tinyauth 日志中的 `domain does not match cookie domain` |
| 直接显示 401 JSON | Nginx 没有 `error_page` / `auth_request_set` | 检查 `X-Tinyauth-Location` 是否被取到 |
| 业务侧没有 `Remote-User` | 身份头未转发 | 检查 `auth_request_set` 与 `proxy_set_header` |
| 登录 401 | `users` 表没有该用户、`disabled=true`、哈希不匹配 | 用 SQL 检查 `users` |
| 启动失败 `failed to migrate database` | 数据库权限/密码问题 | 检查 `.env` 和 PostgreSQL 网络 |
| 启动日志 `Local users ... are ignored` | 仍有旧配置用户 | 删除 `auth.users` / `auth.usersFile` / `auth.userAttributes` |
| `TINYAUTH_NETWORK` 不存在 | 网络名写错或未创建 | `docker network ls` 确认 |
| IP ACL 不生效 | 未配置受信代理 | `TINYAUTH_AUTH_TRUSTEDPROXIES` 设为 Nginx 容器 IP/网段 |

常用命令：

```bash
docker compose -f docker-compose.tinyauth.yml logs --tail=200 tinyauth
docker compose -f docker-compose.tinyauth.yml exec postgres \
  psql -U tinyauth -d tinyauth -c "SELECT username, disabled FROM users;"
docker exec <nginx-container> nginx -t
docker exec <nginx-container> nginx -T | grep -n "server_name"
```

---

## 10. 上线前安全清单

- [ ] `auth.example.com` 与业务域名均为 HTTPS
- [ ] `TINYAUTH_AUTH_SECURECOOKIE=true`
- [ ] Tinyauth 和 PostgreSQL 都没有发布端口到宿主机
- [ ] `TINYAUTH_NETWORK` 是受控的用户自定义网络
- [ ] Postgres 只加入 Tinyauth 内部网络
- [ ] `deploy/.env` 权限为 `600`
- [ ] 已确认 `auth.users` / `auth.usersFile` / `auth.userAttributes` 为空
- [ ] 使用 IP ACL 时已正确配置 `TINYAUTH_AUTH_TRUSTEDPROXIES`
- [ ] 使用 OIDC 时已设置 `TINYAUTH_OIDC_LEGACYSUBENABLED=false`
- [ ] 已开启审计日志
- [ ] 已纳入数据库备份
- [ ] 已验证 Nginx reload 与回滚流程

---

## 附录 A：构建参数

| 参数 | 作用 | 建议值 |
|---|---|---|
| `VERSION` | 版本号 | `local` 或 Git tag |
| `COMMIT_HASH` | 提交哈希 | `git rev-parse --short HEAD` |
| `BUILD_TIMESTAMP` | 构建时间 | UTC 时间 |
| `BUILD_TAGS` | Go build tags | `nomsgpack` |
| `LDFLAGS` | 链接参数 | `-s -w` |

---

## 附录 B：避免 Tinyauth 重建后 502

默认写法：

```nginx
proxy_pass http://tinyauth:3000;
```

Nginx 启动时解析一次。Tinyauth 重建后如果出现 502，执行：

```bash
docker exec <nginx-container> nginx -s reload
```

需要自动跟随容器 IP 变化时，在 server 块使用 Docker 内置 DNS：

```nginx
resolver 127.0.0.11 valid=10s ipv6=off;
set $tinyauth_upstream http://tinyauth:3000;

# location / 中
proxy_pass $tinyauth_upstream;

# /_tinyauth 中
proxy_pass $tinyauth_upstream/api/auth/nginx;
```

> `127.0.0.11` 是 Docker 用户自定义网络的内置 DNS；默认 bridge 网络不可用。

---

## 附录 C：宿主机 Nginx 方案

如果以后改成宿主机安装 Nginx：

- 使用 `deploy/docker-compose.yml`（发布 `127.0.0.1:3000`）；
- 使用 `deploy/nginx/tinyauth.conf`（upstream 为 `127.0.0.1:3000`）；
- 其余步骤（构建、创建用户、运维）相同。

---

## 附录 D：文件清单

```text
deploy/
├── docker-compose.tinyauth.yml    # 全容器部署（两种形态共用）
├── docker-compose.yml             # 宿主机 Nginx 方案
├── env.example                    # 环境变量模板
├── nginx/
│   ├── tinyauth.sso.conf          # 单域名 /sso 参考配置
│   ├── tinyauth-auth.inc          # 多业务 location 共用的鉴权片段
│   ├── tinyauth.container.conf    # 子域名 + 容器化 Nginx 参考配置
│   └── tinyauth.conf              # 宿主机 Nginx 参考配置
└── README.md
```

---

## 附录 E：与开发栈的区别

`docker-compose.dev.yml` 是本地开发栈：Traefik + Vite + SQLite + air 热重载。它**不用于**本文的全容器部署，也不验证你的 Nginx 和 PostgreSQL。不要混用。