# 部署目录

> **当前场景**：只有一个对外 hostname 和一个 HTTPS 端口；Nginx 是容器；业务保持在 `/app1/`、`/app2/` 等路径；Tinyauth 部署在 `/sso/`；无法增加额外 hostname。
>
> Tinyauth 与 PostgreSQL 不发布端口，通过现有 Nginx 所在的 Docker 网络通信。

| 方式 | Compose | Nginx 配置 | 场景 |
|---|---|---|---|
| **单域名 + `/sso`（当前场景）** | `docker-compose.tinyauth.yml` | `nginx/tinyauth.sso.conf` + `nginx/tinyauth-auth.inc` | 一个 hostname/端口 |
| 无域名测试环境 | `docker-compose.tinyauth.yml` | `nginx/tinyauth.sso.test.conf` + `nginx/tinyauth-auth.inc` | 假域名 + 客户端 hosts |

完整构建与部署说明见 [../docs/build-and-deploy-guide.md](../docs/build-and-deploy-guide.md)。

---

## 单域名 + `/sso`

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

## 其他模板

以下文件保留在目录中，但**不适用于当前单域名场景**：

- `docker-compose.yml` + `nginx/tinyauth.conf`：宿主机 Nginx 模式。

当前环境请使用上面的 `/sso` 配置。