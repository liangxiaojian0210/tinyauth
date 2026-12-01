# Tinyauth 构建与部署指导（单域名 + `/sso`，全容器）

> **你的场景**：服务器只有一个对外 hostname 和一个对外 HTTPS 端口；该端口由现有 Nginx 容器接收，再按路径转发给多个业务容器。不能增加子域名，也不能把业务改到 `/app`。
>
> **目标**：业务保持在 `/app1/`、`/app2/` 等路径；Tinyauth 部署在 `/sso/`；用户存储在 PostgreSQL；所有服务容器化。
>
> 本文按这个场景编写。子域名模式和宿主机 Nginx 模式见附录 C、D。

---

## 1. 目标架构

```text
浏览器
  │ https://example.com
  ▼
宿主机唯一端口（443）
  ▼
现有 Nginx 容器
  ├── /app1/*  → 先 auth_request → 业务容器 app1:8080
  ├── /app2/*  → 先 auth_request → 业务容器 app2:8080
  ├── /sso/*   → 剥掉 /sso 前缀 → tinyauth:3000
  └── /_tinyauth（internal）→ tinyauth:3000/api/auth/nginx

Tinyauth ── PostgreSQL
  ├── users
  ├── sessions
  ├── oidc_sessions
  └── oidc_consents
```

关键点：

1. 对外只需要一个 hostname 和一个 HTTPS 端口；
2. Nginx 把 `/sso/` 剥掉前缀后转发给 Tinyauth；
3. 业务路径 `/app1/`、`/app2/` 各自加 `auth_request`，共用 `/_tinyauth` 子请求；
4. Tinyauth 返回的 index.html 会注入 `<base href="/sso/">` 和内联 `window.__TINYAUTH_BASE_PATH__`，保证前端资源和 API 都在 `/sso/` 下；
5. Tinyauth 和 PostgreSQL 不发布端口到宿主机。

---

## 2. 开始前确认这些值

在宿主机执行：

```bash
docker ps --format 'table {{.Names}}\t{{.Image}}\t{{.Ports}}'
docker inspect <nginx-container> \
  --format '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{"\n"}}{{end}}'
docker inspect <app1-container> \
  --format '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{"\n"}}{{end}}'
docker inspect <nginx-container> \
  --format '{{range .Mounts}}{{.Source}} -> {{.Destination}}{{"\n"}}{{end}}'
```

| 值 | 示例 | 说明 |
|---|---|---|
| 对外 hostname | `example.com` | 唯一域名 |
| Nginx 容器名 | `my-nginx` | 用于 reload 和排障 |
| 共享 Docker 网络 | `myproject_default` | Nginx 和业务容器都在其中；只有 `bridge` 时先创建并接入 |
| 业务路径与 upstream | `/app1/` → `app1:8080` | 每个业务一条 |
| 证书路径 | `/etc/nginx/certs/example.com.pem` | 在 Nginx 容器内 |
| Nginx 配置位置 | bind mount 的宿主机目录 | 如果没有 bind mount，建议改成 bind mount |

如果只有 `bridge` 网络：

```bash
docker network create tinyauth-net
docker network connect tinyauth-net <nginx-container>
docker network connect tinyauth-net <app1-container>
```

之后使用 `TINYAUTH_NETWORK=tinyauth-net`。

> `/sso` 必须未被业务占用。如果业务已经使用 `/sso`，请换一个前缀，并同步修改 `TINYAUTH_BASE_PATH` 和 Nginx 配置。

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

构建内容：

- React 前端；
- Go 二进制（前端产物嵌入）；
- SQLite/PostgreSQL 迁移，包括 `users` 表。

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

使用 [deploy/docker-compose.tinyauth.yml](../deploy/docker-compose.tinyauth.yml)。

### 4.1 准备 `.env`

```bash
cd deploy
cp env.example .env
chmod 600 .env
```

编辑 `deploy/.env`：

```dotenv
POSTGRES_PASSWORD=用 openssl rand -hex 32 生成

# 只填 origin，不要带 /sso
TINYAUTH_APPURL=https://example.com

# 单域名子路径模式，必须设置
TINYAUTH_BASE_PATH=/sso

# 第 2 步找到的共享网络
TINYAUTH_NETWORK=myproject_default
```

> `env.example` 中 `TINYAUTH_BASE_PATH` 默认是注释状态；`/sso` 模式需要手动取消注释或直接添加。

### 4.2 启动

```bash
cd deploy
docker compose -f docker-compose.tinyauth.yml up -d --build
docker compose -f docker-compose.tinyauth.yml logs -f tinyauth
```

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

```bash
docker exec <nginx-container> wget -qO- http://tinyauth:3000/api/healthz
```

能返回 2xx/JSON 即正常。失败时检查 `TINYAUTH_NETWORK` 和容器网络。

---

## 5. 创建第一个用户

```bash
cd deploy
docker compose -f docker-compose.tinyauth.yml run --rm tinyauth user create --interactive
```

输出示例：

```sql
INSERT INTO users (username, password_hash, totp_secret, attributes, disabled)
VALUES ('alice', '$2a$10$...', '', '{}', false);
```

执行：

```bash
docker compose -f docker-compose.tinyauth.yml exec postgres \
  psql -U tinyauth -d tinyauth
```

粘贴 SQL。写入后无需重启 Tinyauth。

可选 TOTP：

```bash
docker compose -f docker-compose.tinyauth.yml run --rm tinyauth totp generate --interactive
# 输入 alice:$2a$10$...
# 执行输出中的 UPDATE users SET totp_secret = ...
```

---

## 6. 配置现有 Nginx

### 6.1 文件位置

参考配置：

- [deploy/nginx/tinyauth.sso.conf](../deploy/nginx/tinyauth.sso.conf)：完整 server 块；
- [deploy/nginx/tinyauth-auth.inc](../deploy/nginx/tinyauth-auth.inc)：每个业务 location 共用的鉴权片段。

把两个文件放到 Nginx 容器的 `/etc/nginx/conf.d/` 下。如果 Nginx 配置是 bind mount，编辑宿主机上的源文件；如果是打进镜像的，建议改成 bind mount。

### 6.2 如果已有 server 块

保留现有 `server`、`listen`、`server_name`、证书和业务 `location`，只加入：

1. `/sso` 跳转和 `/sso/` 反代；
2. `/_tinyauth` 内部子请求；
3. `error_page` 和 `@tinyauth_login`；
4. 每个业务 location 里的 `include /etc/nginx/conf.d/tinyauth-auth.inc;`。

完整的 Tinyauth 部分：

```nginx
location = /sso {
    return 301 /sso/$is_args$args;
}

location /sso/ {
    proxy_pass http://tinyauth:3000/;   # 末尾斜杠剥掉 /sso/

    proxy_set_header Host              $host;
    proxy_set_header X-Real-IP         $remote_addr;
    proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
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
```

每个业务 location：

```nginx
location /app1/ {
    include /etc/nginx/conf.d/tinyauth-auth.inc;
    proxy_pass http://app1:8080;
}

location /app2/ {
    include /etc/nginx/conf.d/tinyauth-auth.inc;
    proxy_pass http://app2:8080;
}
```

`tinyauth-auth.inc` 的内容：

- `auth_request /_tinyauth;`
- `auth_request_set` 取出 `Remote-*` 和 `X-Tinyauth-Location`；
- `proxy_set_header Remote-*` 传给业务；
- 公共 `Host`、`X-Real-IP`、`X-Forwarded-*` 头。

### 6.3 关键点

- `/sso/` 必须用 `proxy_pass http://tinyauth:3000/;`（末尾斜杠）剥前缀；
- `/_tinyauth` 保持在根路径，**不要**加 `/sso`；
- `error_page` 只拦截 Nginx 自己产生的 401/403（`auth_request` 失败），不会拦截业务服务的 401，因为 `proxy_intercept_errors` 默认关闭；
- 如果业务服务本身也返回 401，不会被重定向到登录页。

### 6.4 多个业务与 ACL

多个业务路径可以共用同一份 `tinyauth-auth.inc`。注意：

- 所有路径共享同一 host 的 Cookie 和会话；
- Tinyauth 的静态 `apps` ACL 按 **domain** 匹配；多个同域 `apps` 配置会报 `domain matched multiple apps`；
- 如果需要按路径区分用户/组权限，使用一个域名配置 + `path.allow` / `path.block`。

### 6.5 生效

```bash
docker exec <nginx-container> nginx -t
docker exec <nginx-container> nginx -s reload
```

---

## 7. 验证

### 7.1 健康检查

```bash
docker exec <nginx-container> wget -qO- http://tinyauth:3000/api/healthz
```

### 7.2 子请求

```bash
docker exec <nginx-container> \
  wget -S -O /dev/null \
  --header='X-Original-URL: https://example.com/app1/' \
  http://tinyauth:3000/api/auth/nginx
```

预期：

```http
HTTP/1.1 401 Unauthorized
X-Tinyauth-Location: https://example.com/sso/login?redirect_uri=...&login_for=app
```

### 7.3 登录页与资源

```bash
curl -sk https://example.com/sso/login | grep -o '<base href="[^"]*">'
```

预期：

```html
<base href="/sso/">
```

浏览器打开 `https://example.com/sso/login`，在 DevTools 中确认：

- JS/CSS 从 `/sso/assets/...` 加载；
- API 请求发往 `/sso/api/...`；
- 没有请求落到 `/assets` 或业务路径。

### 7.4 完整流程

1. 打开 `https://example.com/app1/`；
2. 未登录时跳转 `https://example.com/sso/login?...`；
3. 用第 5 步创建的用户登录；
4. 登录成功后跳回 `/app1/`；
5. 对 `/app2/` 重复验证；
6. 已登录状态下再访问其他业务路径，应直接放行。

---

## 8. 日常运维

以下命令在 `deploy/` 目录执行。

### 8.1 日志

```bash
docker compose -f docker-compose.tinyauth.yml logs -f tinyauth
docker compose -f docker-compose.tinyauth.yml ps
```

### 8.2 备份与恢复

```bash
# 备份
docker compose -f docker-compose.tinyauth.yml exec postgres \
  pg_dump -U tinyauth tinyauth > tinyauth_backup.sql

# 恢复
docker compose -f docker-compose.tinyauth.yml stop tinyauth
docker compose -f docker-compose.tinyauth.yml exec -T postgres \
  psql -U tinyauth -d tinyauth < tinyauth_backup.sql
docker compose -f docker-compose.tinyauth.yml start tinyauth
```

数据库包含密码哈希与 TOTP 密钥，备份文件按敏感数据保护。

### 8.3 升级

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

修改密码：

```sql
UPDATE users SET password_hash = '$2a$10$...' WHERE username = 'alice';
```

禁用 / 启用 / 删除：

```sql
UPDATE users SET disabled = true  WHERE username = 'alice';
UPDATE users SET disabled = false WHERE username = 'alice';
DELETE FROM users WHERE username = 'alice';
```

修改立即生效；禁用或删除后，已有会话在下一次请求失效。

### 8.5 回滚

如果回滚到**不支持 base path** 的旧版本：

1. 旧版本不会注入 `<base href="/sso/">`，前端会从 `/assets` 加载资源；
2. 需要同时把 Nginx 恢复为根路径部署，或继续使用支持 base path 的镜像；
3. 数据库中的 `users` 表可以保留，旧版本不读取它。

---

## 9. 故障排查

| 现象 | 可能原因 | 处理 |
|---|---|---|
| `/sso/login` 能打开但资源 404 | Nginx 没剥前缀，或 `<base>` 未注入 | 确认 `proxy_pass http://tinyauth:3000/;` 末尾有 `/`；确认 index.html 里有 `<base href="/sso/">` |
| 资源请求落到 `/assets`（没有 `/sso`） | 访问了旧缓存页面，或镜像不是支持 base path 的版本 | 强制刷新；确认镜像包含本次改动 |
| 子请求 404 | 子请求路径写错 | 必须是 `http://tinyauth:3000/api/auth/nginx`，不能带 `/sso` |
| 子请求 400 | `X-Original-URL` 缺失/格式错 | 必须是 `$scheme://$http_host$request_uri` |
| 登录后一直跳登录页 | Cookie 未生效 | 确认 HTTPS、`TINYAUTH_AUTH_SECURECOOKIE=true` |
| 登录后跳 `/sso/error` | base path / 域名配置问题 | 查看 Tinyauth 日志 |
| 502 Bad Gateway | Nginx 与 Tinyauth 不在同一网络或 DNS 缓存 | `docker exec <nginx> wget -qO- http://tinyauth:3000/api/healthz`；`nginx -s reload` |
| 业务侧没有 `Remote-User` | 未 include 鉴权片段或头未转发 | 检查 `tinyauth-auth.inc` 和 location 的 `include` |
| 登录返回 401 | `users` 表无用户、`disabled=true`、哈希不匹配 | 用 SQL 检查 `users` |
| 启动失败：`OIDC provider mode is not supported` | 配置了 `oidc.clients` 且设置了 base path | `/sso` 模式暂不支持 OIDC Provider，移除 clients 或改用根路径 |
| 启动日志 OAuth warning | 配置了 `oauth.providers` 且设置了 base path | OAuth 登录未纳入本次验证；只用本地 + TOTP 时可忽略 |
| 启动失败：`app url must not contain a path` | `TINYAUTH_APPURL` 带了 `/sso` | 只填 origin，路径放到 `TINYAUTH_BASE_PATH` |
| `include` 文件找不到 | `tinyauth-auth.inc` 未复制到容器 | 复制到 `/etc/nginx/conf.d/` 后 reload |
| 多个同域 `apps` 配置报错 | ACL 按 domain 匹配 | 改用一个域名配置 + `path.allow/block` |

---

## 10. 上线前安全清单

- [ ] 对外只开放一个 HTTPS 端口
- [ ] `TINYAUTH_AUTH_SECURECOOKIE=true`
- [ ] Tinyauth 和 PostgreSQL 没有发布端口到宿主机
- [ ] `TINYAUTH_NETWORK` 是受控的用户自定义网络
- [ ] `deploy/.env` 权限为 `600`，未提交到 git
- [ ] `/sso` 未被业务占用
- [ ] `TINYAUTH_APPURL` 只填 origin，`TINYAUTH_BASE_PATH=/sso`
- [ ] 使用 IP ACL 时已配置 `TINYAUTH_AUTH_TRUSTEDPROXIES`
- [ ] OIDC Provider 未在一个 base path 部署中启用
- [ ] 已开启审计日志
- [ ] 数据库已纳入备份
- [ ] 已验证登录、资源加载、多业务跳转和回滚流程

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

Nginx 启动时解析一次。Tinyauth 重建后如果出现 502：

```bash
docker exec <nginx-container> nginx -s reload
```

需要自动跟随容器 IP 变化时，在 server 块使用 Docker 内置 DNS：

```nginx
resolver 127.0.0.11 valid=10s ipv6=off;
set $tinyauth_upstream http://tinyauth:3000;

location /sso/ {
    proxy_pass $tinyauth_upstream/;
    # ...
}
```

> `127.0.0.11` 是 Docker 用户自定义网络的内置 DNS；默认 bridge 网络不可用。

---

## 附录 C：子域名模式（备选）

如果 IT 能增加 `auth.example.com` 子域名：

- `TINYAUTH_APPURL=https://auth.example.com`；
- `TINYAUTH_BASE_PATH` 留空；
- 使用 [deploy/nginx/tinyauth.container.conf](../deploy/nginx/tinyauth.container.conf)；
- 业务域名使用 `app.example.com`；
- 其余步骤相同。

---

## 附录 D：宿主机 Nginx 模式（备选）

Nginx 直接安装在宿主机时：

- 使用 [deploy/docker-compose.yml](../deploy/docker-compose.yml)（发布 `127.0.0.1:3000`）；
- 使用 [deploy/nginx/tinyauth.conf](../deploy/nginx/tinyauth.conf)（upstream 为 `127.0.0.1:3000`）；
- 其余步骤相同。

---

## 附录 E：文件清单

```text
deploy/
├── docker-compose.tinyauth.yml    # 全容器部署（/sso 与子域名模式共用）
├── docker-compose.yml             # 宿主机 Nginx 方案
├── env.example                    # 环境变量模板
├── nginx/
│   ├── tinyauth.sso.conf          # 单域名 /sso 主配置
│   ├── tinyauth.sso.test.conf     # 无域名测试环境（HTTP + hosts）
│   ├── tinyauth-auth.inc          # 多业务 location 共用的鉴权片段
│   ├── tinyauth.container.conf    # 子域名 + 容器化 Nginx
│   └── tinyauth.conf              # 宿主机 Nginx
└── README.md
```

---

## 附录 F：无域名的测试环境

测试环境没有域名时，**不能**直接用 IP 作为 `TINYAUTH_APPURL`：

- `SafeParseAppURL` 明确拒绝 IP 地址；
- Cookie 域名计算要求 hostname 至少有两段（裸 `localhost` 不行）。

推荐方案：使用一个假域名 + 客户端 hosts 文件 + HTTP。

### G.1 配置

选择 `app.example.com` 这类多段假域名，在**测试客户端**（浏览器所在机器）的 hosts 文件中加入：

```text
<server-ip> app.example.com
```

Windows：`C:\Windows\System32\drivers\etc\hosts`（需要管理员权限）。
Linux/macOS：`/etc/hosts`。

`deploy/.env`：

```dotenv
TINYAUTH_APPURL=http://app.example.com:8080
TINYAUTH_BASE_PATH=/sso
TINYAUTH_AUTH_SECURECOOKIE=false
TINYAUTH_NETWORK=<nginx 所在网络>
```

> 如果 Nginx 容器对外映射的是 80，则 `TINYAUTH_APPURL` 不带 `:8080`。
> 这里使用 HTTP，所以 `TINYAUTH_AUTH_SECURECOOKIE=false`；正式环境必须改回 HTTPS 并设为 `true`。

### G.2 Nginx

使用 [deploy/nginx/tinyauth.sso.test.conf](../deploy/nginx/tinyauth.sso.test.conf)：

- `listen 80;`，无证书；
- `server_name app.example.com;`
- `/sso/` 剥前缀到 Tinyauth；
- `/whoami/` 作为示例业务；
- `/_tinyauth` 内部鉴权子请求。

如果 Nginx 容器内监听 80，把它映射到宿主机的测试端口：

```yaml
ports:
  - "8080:80"
```

### G.3 快速冒烟测试

在同一 Docker 网络启动一个 whoami 容器：

```bash
docker run -d --name whoami --network <network> traefik/whoami
```

然后：

1. 浏览器打开 `http://app.example.com:8080/whoami/`；
2. 应跳转到 `http://app.example.com:8080/sso/login?...`；
3. 用第 5 步创建的用户登录；
4. 登录后回到 `/whoami/`，页面应显示 `Remote-User` 等头。

### G.4 无法修改 hosts 时

如果测试客户端不能修改 hosts：

- 使用 `sslip.io` / `nip.io` 这类通配 DNS：
  `http://app.<server-ip>.sslip.io:8080`
  `TINYAUTH_APPURL=http://app.<server-ip>.sslip.io:8080`
  （要求测试环境能访问公网 DNS）；
- 或在测试环境内部署一个本地 DNS，把假域名解析到服务器 IP。

### G.5 HTTPS（可选）

如果测试环境需要 HTTPS：

1. 用 `mkcert` 或自签证书为 `app.example.com` 生成证书；
2. 在测试客户端信任该证书；
3. Nginx 改为 `listen 443 ssl;` 并配置证书；
4. `TINYAUTH_APPURL=https://app.example.com`，`TINYAUTH_AUTH_SECURECOOKIE=true`。

### G.6 限制

- 此模式只验证本地用户名密码 + TOTP + ForwardAuth；
- OIDC Provider 在 `/sso` 下仍不支持；
- OAuth 登录未纳入验证。

---

## 附录 G：与开发栈的区别

`docker-compose.dev.yml` 是本地开发栈：Traefik + Vite + SQLite + air 热重载。它**不用于**本文的部署，也不验证你的 Nginx 和 PostgreSQL。不要混用。