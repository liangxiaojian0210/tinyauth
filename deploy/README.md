# 部署目录

> 只需要一个对外 hostname 和一个 HTTPS 端口。Tinyauth 可以部署在 `/sso`，业务保持在 `/app1`、`/app2` 等路径；Tinyauth 与 PostgreSQL 不发布端口。

本目录提供三种部署方式：

| 方式 | Compose | Nginx 配置 | 适用场景 |
|---|---|---|---|
| **单域名 + /sso（你的场景）** | `docker-compose.tinyauth.yml` | `nginx/tinyauth.sso.conf` + `nginx/tinyauth-auth.inc` | 只有一个 hostname/端口，不能加子域名 |
| 无域名测试环境 | `docker-compose.tinyauth.yml` | `nginx/tinyauth.sso.test.conf` + `nginx/tinyauth-auth.inc` | 没有 DNS 域名，用假域名 + hosts |
| 全容器 + 子域名 | `docker-compose.tinyauth.yml` | `nginx/tinyauth.container.conf` | 可以增加 `auth.example.com` |
| 宿主机 Nginx | `docker-compose.yml` | `nginx/tinyauth.conf` | Nginx 直接装在宿主机 |

完整构建与部署说明见 [../docs/build-and-deploy-guide.md](../docs/build-and-deploy-guide.md)。

---

## 单域名 + `/sso`（推荐）

### 1. 找到 Nginx 网络

```bash
docker inspect <nginx-container> \
  --format '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{"\n"}}{{end}}'
```

选一个 Nginx 和业务容器都在的用户自定义网络。只有 `bridge` 时先创建并接入：

```bash
docker network create tinyauth-net
docker network connect tinyauth-net <nginx-container>
docker network connect tinyauth-net <app1-container>
```

### 2. 配置 `.env`

```bash
cd deploy
cp env.example .env
chmod 600 .env
```

```dotenv
POSTGRES_PASSWORD=用 openssl rand -hex 32 生成
TINYAUTH_APPURL=https://example.com      # 只填 origin，不带 /sso
TINYAUTH_BASE_PATH=/sso
TINYAUTH_NETWORK=myproject_default
```

> `env.example` 中 `TINYAUTH_BASE_PATH` 默认是注释状态；`/sso` 模式需要手动取消注释或添加这一行。

### 3. 启动

```bash
docker compose -f docker-compose.tinyauth.yml up -d --build
docker compose -f docker-compose.tinyauth.yml logs -f tinyauth
```

### 4. 创建用户

```bash
docker compose -f docker-compose.tinyauth.yml run --rm tinyauth user create --interactive
docker compose -f docker-compose.tinyauth.yml exec postgres psql -U tinyauth -d tinyauth
```

### 5. 配置 Nginx

把 `nginx/tinyauth.sso.conf` 和 `nginx/tinyauth-auth.inc` 复制到 Nginx 容器的 `/etc/nginx/conf.d/`，替换域名、证书和业务 upstream：

```bash
docker exec <nginx-container> nginx -t
docker exec <nginx-container> nginx -s reload
```

### 6. 验证

```bash
docker exec <nginx-container> wget -qO- http://tinyauth:3000/api/healthz
docker exec <nginx-container> \
  wget -S -O /dev/null \
  --header='X-Original-URL: https://example.com/app1/' \
  http://tinyauth:3000/api/auth/nginx
```

预期：健康检查返回 2xx；子请求返回 401 + `X-Tinyauth-Location`，且地址包含 `/sso/login`。

---

## 无域名测试环境

测试环境没有域名时，不能用 IP 作为 `TINYAUTH_APPURL`（代码拒绝 IP），也不能用裸 `localhost`（Cookie 域名要求多段）。

推荐：

1. 在测试客户端的 hosts 文件中加入 `<server-ip> app.example.com`；
2. `.env` 使用：
   ```dotenv
   TINYAUTH_APPURL=http://app.example.com:8080
   TINYAUTH_BASE_PATH=/sso
   TINYAUTH_AUTH_SECURECOOKIE=false
   ```
3. Nginx 使用 `nginx/tinyauth.sso.test.conf`（HTTP、`listen 80`）；
4. 浏览器访问 `http://app.example.com:8080/sso/login`。

完整步骤见 `docs/build-and-deploy-guide.md` 附录 F。

---

## 全容器 + 子域名（备选）

### 1. 找到 Nginx 的网络和业务容器

```bash
docker ps --format 'table {{.Names}}\t{{.Image}}\t{{.Ports}}'
docker inspect <nginx-container> \
  --format '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{"\n"}}{{end}}'
docker inspect <app-container> \
  --format '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{"\n"}}{{end}}'
```

记下 Nginx 所在的**用户自定义网络**名称，例如 `myproject_default`。最好选择 Nginx 和业务容器都在的那个网络。

如果只有 `bridge`，创建并接入：

```bash
docker network create tinyauth-net
docker network connect tinyauth-net <nginx-container>
docker network connect tinyauth-net <app-container>
```

### 2. 配置 `.env`

```bash
cd deploy
cp env.example .env
chmod 600 .env
```

编辑 `.env`：

```dotenv
POSTGRES_PASSWORD=用 openssl rand -hex 32 生成
TINYAUTH_APPURL=https://auth.example.com
# 子域名模式必须为空/未设置，不要保留 env.example 里的注释行
TINYAUTH_BASE_PATH=
TINYAUTH_NETWORK=myproject_default
```

### 3. 启动

```bash
docker compose -f docker-compose.tinyauth.yml up -d --build
docker compose -f docker-compose.tinyauth.yml logs -f tinyauth
```

Tinyauth 不发布端口，只加入 `TINYAUTH_NETWORK`，Nginx 通过 `tinyauth:3000` 访问。

### 4. 创建第一个用户

```bash
docker compose -f docker-compose.tinyauth.yml run --rm tinyauth user create --interactive
```

把输出的 `INSERT INTO users ...` 在数据库执行：

```bash
docker compose -f docker-compose.tinyauth.yml exec postgres psql -U tinyauth -d tinyauth
```

### 5. 修改现有 Nginx

- 业务域名的 server 块：加入 `auth_request`、`auth_request_set`、`proxy_set_header Remote-*`、`/_tinyauth` location、`error_page`；
- Tinyauth 域名：新增 server 块，`proxy_pass http://tinyauth:3000;`；
- 完整片段见 `nginx/tinyauth.container.conf` 或指导文档第 6 节。

reload：

```bash
docker exec <nginx-container> nginx -t
docker exec <nginx-container> nginx -s reload
```

### 6. 验证

```bash
docker exec <nginx-container> wget -qO- http://tinyauth:3000/api/healthz
docker exec <nginx-container> \
  wget -S -O /dev/null \
  --header='X-Original-URL: https://app.example.com/' \
  http://tinyauth:3000/api/auth/nginx
```

预期：健康检查返回 2xx；子请求返回 401 + `X-Tinyauth-Location`。

---

## 宿主机 Nginx

使用 `docker-compose.yml` + `nginx/tinyauth.conf`，步骤见指导文档附录 C。

---

## 说明

- `deploy/.env` 已被 `.gitignore` 忽略。
- 配置中的 `auth.users`、`auth.usersFile`、`auth.userAttributes` 已被忽略，用户只从 `users` 表读取。
- 数据库包含密码哈希与 TOTP 密钥，必须限制访问并纳入备份。
- `docker-compose.dev.yml` 是本地开发栈（Traefik + Vite + SQLite），不要用于部署。