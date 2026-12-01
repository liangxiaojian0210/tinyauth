# 设计：Tinyauth 子路径部署支持（运行时 base path）

- 日期：2026-12-01
- 分支：`feat/base-path-support`
- 状态：待评审

## 1. 背景

部署环境只分配：

- 一个对外 hostname；
- 一个对外 HTTPS 端口；
- 不能增加子域名；
- 业务服务必须保持在 `https://<domain>/`，不能迁移到 `/app`；
- 所有服务容器化。

Tinyauth 默认假设自己位于独立 origin 的根路径：

- `SafeParseAppURL` 只保留 `scheme://host[:port]`，路径会被丢弃；
- 前端 Vite `base` 默认 `/`，静态资源是 `/assets/...`；
- 前端路由是 `/login`、`/totp`、`/logout`；
- API 调用是绝对路径 `/api/...`；
- 后端重定向是 `AppURL + "/login"` 等。

因此不能直接把 Tinyauth 挂到 `https://<domain>/sso`。本设计让同一镜像在运行时通过环境变量支持子路径，同时保持根路径部署兼容。

## 2. 目标

1. 支持 `TINYAUTH_BASE_PATH=/sso`，Tinyauth 在 `https://<domain>/sso/` 下完整工作。
2. 业务服务保持在 `https://<domain>/`，不做任何修改。
3. 前端、API、静态资源、重定向、Cookie、ForwardAuth 全部适配前缀。
4. 同一镜像通过运行时环境变量切换前缀，不需要重新构建。
5. `TINYAUTH_BASE_PATH` 为空时，根路径行为与现在一致。
6. 覆盖本地用户名密码登录、TOTP、Session、ACL、Nginx ForwardAuth。

## 3. 非目标

- 不支持 OIDC Provider 模式在 base path 下工作（配置了 OIDC clients 时启动报错）。
- 不保证 OAuth 登录按钮在 base path 下可用（启动时告警，本次只验证本地 + TOTP）。
- 不支持一个实例同时服务多个 base path。
- 不修改业务服务，不增加子域名或端口。
- 不做任意路径重写或 HTML 运行时代理。

## 4. 关键决策

| 决策 | 选择 | 理由 |
|---|---|---|
| 前缀来源 | 运行时环境变量 `TINYAUTH_BASE_PATH` | 同一镜像可配置，不用重建 |
| AppURL 语义 | `TINYAUTH_APPURL` 只填 origin；运行时 AppURL = origin + base path | 避免路径重复和歧义 |
| 前缀剥离 | Nginx 剥离 `/<prefix>/` 后转发给 Tinyauth | 后端路由保持根路径，改动最小 |
| 前端运行时注入 | 后端在 index.html 注入 `<base>` 和内联 `window.__TINYAUTH_BASE_PATH__` | 解决嵌套路由下相对资源解析；运行时配置生效 |
| 前端构建 base | Vite `base: "./"` | 根路径和子路径都能解析相对资源 |
| 路由/API 前缀 | React Router `basename` + axios `baseURL` | 集中处理，避免逐处拼接 |
| OIDC Provider | base path 下启动报错 | issuer/discovery 目前不支持路径 |
| OAuth 登录 | base path 下启动告警，不纳入验证 | 本次范围只到本地 + TOTP |

## 5. 配置模型

### 5.1 新增配置

`Config` 增加：

```go
BasePath string `description:"Base path when Tinyauth is served under a subpath, e.g. /sso. Empty means root." yaml:"basePath,omitempty"`
```

`RuntimeConfig` 增加：

```go
BasePath string
```

环境变量：

```dotenv
TINYAUTH_APPURL=https://your-domain.com
TINYAUTH_BASE_PATH=/sso
```

> paerser 对字段 `BasePath` 的原生环境变量名是 `TINYAUTH_BASEPATH`。为了兼容更易读的写法，`loader_env.go` 会把 `TINYAUTH_BASE_PATH` 映射为 `TINYAUTH_BASEPATH`；两者等价，不要同时设置不同的值。

### 5.2 归一化与校验

新增：

```go
func NormalizeBasePath(raw string) (string, error)
func ComposeAppURL(origin string, basePath string) string
```

规则：

- 空字符串、`/` → 返回空字符串（根路径）。
- 去除首尾空白。
- 没有前导 `/` 时补上。
- 去除尾随 `/`。
- 拒绝：
  - 包含 `..` 的路径段；
  - `//`；
  - `?`、`#`、`\`、控制字符；
  - 任何非 `[A-Za-z0-9._~/-]` 字符。
- 示例：`sso` → `/sso`；`/sso/` → `/sso`；`/a/b/` → `/a/b`。

### 5.3 AppURL 组合

启动时：

1. 用 `SafeParseAppURL` 校验 `TINYAUTH_APPURL`。
2. 如果 `TINYAUTH_APPURL` 原始值包含非根路径、query 或 fragment，返回错误：
   `app url must not contain a path; use TINYAUTH_BASE_PATH instead`。
3. `NormalizeBasePath(TINYAUTH_BASE_PATH)`。
4. `runtime.BasePath = basePath`。
5. `runtime.AppURL = ComposeAppURL(parsedOrigin, basePath)`。

之后所有使用 `runtime.AppURL` 的地方（登录跳转、unauthorized、error、OAuth 默认回调、context API）自动带前缀。

### 5.4 启动校验

- `basePath != ""` 且配置了 `oidc.clients` → 返回错误：
  `OIDC provider mode is not supported with TINYAUTH_BASE_PATH yet`。
- `basePath != ""` 且配置了 `oauth.providers` → 记录 warning：
  `OAuth login under TINYAUTH_BASE_PATH is not covered by this version`，不阻断启动。

## 6. 架构与数据流

```text
浏览器
  │
  ├─ https://domain/          → Nginx location /      → auth_request → 业务容器
  │
  ├─ https://domain/sso/      → Nginx location /sso/  → 剥掉 /sso → Tinyauth /
  ├─ https://domain/sso/api/  → Nginx location /sso/  → Tinyauth /api/
  └─ 其他 /sso/* 路径          → Nginx location /sso/  → Tinyauth /...（SPA）

Nginx 内部鉴权子请求：
  /_tinyauth → http://tinyauth:3000/api/auth/nginx
```

登录流程：

1. 浏览器访问 `https://domain/`。
2. Nginx `auth_request` 收到 401 + `X-Tinyauth-Location: https://domain/sso/login?redirect_uri=...`。
3. 浏览器访问 `/sso/login`。
4. Nginx 剥掉 `/sso`，Tinyauth 返回 `index.html`。
5. Tinyauth 返回的 index.html 已注入 `<base href="/sso/">` 和内联 `window.__TINYAUTH_BASE_PATH__="/sso"`。
6. 前端以 `basename=/sso` 启动，axios 以 `/sso` 为 baseURL。
7. 登录成功后按 `redirect_uri` 回到业务页面。

## 7. 后端改动

### 7.1 配置与运行时

- `internal/model/config.go`：新增 `BasePath`。
- `internal/model/runtime.go`：新增 `BasePath`。
- `internal/utils/base_path.go`（新文件）：`NormalizeBasePath`、`ComposeAppURL`、`ResolveAppURL`。
- `internal/utils/loaders/loader_env.go`：支持 `TINYAUTH_BASE_PATH` → `TINYAUTH_BASEPATH` 别名。
- `internal/bootstrap/app_bootstrap.go`：
  - 校验 AppURL 不含路径；
  - 计算 base path 和 runtime AppURL；
  - 设置 `runtime.BasePath`；
  - OIDC/OAuth 校验或告警。

### 7.2 UI 中间件：注入运行时 base path

`internal/middleware/ui_middleware.go`：

- `UIMiddlewareInput` 增加：

```go
RuntimeConfig *model.RuntimeConfig
```

- `UIMiddleware` 在启动时读取 `dist/index.html`，在 `<head>` 之后插入运行时片段，并缓存结果：

```go
snippet := fmt.Sprintf(
    "<base href=%q>\n<script>window.__TINYAUTH_BASE_PATH__ = %s;</script>\n",
    baseHref, basePathJSON,
)

injected := strings.Replace(string(indexHTML), "<head>", "<head>\n"+snippet, 1)
```

以 `/sso` 为例，注入结果：

```html
<head>
<base href="/sso/">
<script>window.__TINYAUTH_BASE_PATH__ = "/sso";</script>
...
```

根路径部署时：

```html
<base href="/">
<script>window.__TINYAUTH_BASE_PATH__ = "";</script>
```

- 不依赖 HTML 注释占位符，避免构建工具删除注释；直接匹配 `<head>`。
- 如果读取到的 index.html 没有 `<head>`（例如开发环境的占位文件），记录 warning 并返回原始 HTML，不阻断启动。
- `<base>` 必须出现在所有相对资源之前，用来解决嵌套路由（如 `/sso/oidc/authorize`）下 `./assets/...` 的解析问题。仅靠外部 `runtime-config.js` 无法解决这一点。
- base path 的 JSON 转义使用 `encoding/json`；`NormalizeBasePath` 已限制安全字符集。
- UI 中间件对以下请求直接返回注入后的 HTML：
  - `path == ""` 或 `path == "index.html"`；
  - 其他不存在的静态路径（SPA fallback），保持现有逻辑，但改为返回注入后的 HTML。
- `assets/` 等真实静态文件仍由 `http.FileServerFS` 提供。
- 注入后的 HTML 使用 `Content-Type: text/html; charset=utf-8`，缓存策略沿用现有 15 分钟。
- 根路径部署时 `<base href="/">`，行为与现在一致。

> 不需要单独的 `/runtime-config.js` 端点。运行时值通过内联脚本同步可用，且 `<base>` 在资源解析前生效。

### 7.3 OIDC / OAuth

- `internal/service/oidc_service.go` 的 `NewOIDCService`：
  - 如果 `len(i.Config.OIDC.Clients) > 0` 且 `i.Runtime.BasePath != ""`，返回错误。
- `internal/bootstrap/app_bootstrap.go`：
  - 如果 `len(app.config.OAuth.Providers) > 0` 且 `basePath != ""`，记录 warning。

### 7.4 重定向

以下位置继续使用 `runtime.AppURL`，无需逐个加前缀：

- `proxy_controller.go`：`/login`、`/unauthorized`、`/error`；
- `oauth_controller.go`：`/error`、`/unauthorized`；
- `user_controller.go`：登录后的跳转由前端处理；
- `context_controller.go`：返回给前端的 `AppURL` 已包含前缀。

## 8. 前端改动

### 8.1 构建

`frontend/vite.config.ts`：

```ts
export default defineConfig({
  base: "./",
  // ...
});
```

所有静态资源以相对路径输出，根路径和 `/sso` 都能按文档 URL 解析。

### 8.2 `index.html`

- 不需要加入运行时代码；后端会在 `<head>` 后注入 `<base>` 和内联脚本。
- favicon / apple-touch-icon / manifest 改为 `%BASE_URL%...`。
- `frontend/public/site.webmanifest` 的图标改为相对路径：

```json
"src": "./web-app-manifest-192x192.png"
```

### 8.3 运行时 base path 工具

新增 `frontend/src/lib/base-path.ts`：

```ts
declare global {
  interface Window {
    __TINYAUTH_BASE_PATH__?: string;
  }
}

const normalize = (value: string): string =>
  value.trim().replace(/\/+$/, "");

export const basePath = normalize(window.__TINYAUTH_BASE_PATH__ ?? "");

export const withBasePath = (path: string): string => {
  if (!path.startsWith("/")) {
    return path;
  }
  if (basePath && (path === basePath || path.startsWith(`${basePath}/`))) {
    return path;
  }
  return `${basePath}${path}` || "/";
};

export const resolveAssetUrl = (url: string): string => {
  if (!url.startsWith("/")) {
    return url;
  }
  return withBasePath(url);
};
```

### 8.4 启动配置

`frontend/src/main.tsx`：

- `axios.defaults.baseURL = basePath;`
- `<BrowserRouter basename={basePath || "/"}>`。

这样所有 `axios.get("/api/...")` 在 `/sso` 下自动变成 `/sso/api/...`。

### 8.5 绝对跳转

所有 `window.location.replace/assign` 的站内绝对路径用 `withBasePath`：

| 文件 | 位置 | 处理 |
|---|---|---|
| `components/quick-actions/quick-actions.tsx` | `/login` | `withBasePath` |
| `pages/logout-page.tsx` | `/login` | `withBasePath` |
| `pages/forgot-password-page.tsx` | `/login` | `withBasePath` |
| `pages/login-page.tsx` | `/totp`、`loginForUrl` | `withBasePath` |
| `pages/totp-page.tsx` | `loginForUrl` | `withBasePath` |

不需要处理：

- `<Navigate to="/...">` 和 `navigate("/...")`：React Router 的 `basename` 会自动加前缀。
- `window.location.replace(data.data.url)` / `redirect_uri`：这些是外部或完整的业务 URL。
- `domain-warning.tsx` 的 `${appUrl}/login`：`appUrl` 来自后端，已包含 base path。
- `continue-page.tsx` 的 `urlHref`：外部 redirect_uri。

### 8.6 资源 URL

`components/layout/layout.tsx`：

```tsx
backgroundImage: `url(${resolveAssetUrl(ui.backgroundImage)})`
```

- 默认 `/background.webp` 在 `/sso` 下变成 `/sso/background.webp`。
- 自定义 `backgroundCss` 中的绝对 `url(...)` 不做自动改写，文档说明需要自行带前缀。

## 9. Nginx 与部署

### 9.1 Nginx

```nginx
location = /sso {
    return 301 /sso/;
}

location /sso/ {
    proxy_pass http://tinyauth:3000/;   # 末尾斜杠剥掉 /sso/
    proxy_set_header Host              $host;
    proxy_set_header X-Real-IP         $remote_addr;
    proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}

location / {
    auth_request /_tinyauth;
    # auth_request_set / proxy_set_header Remote-* ...
    proxy_pass http://your-app:8080;
}

location = /_tinyauth {
    internal;
    proxy_pass http://tinyauth:3000/api/auth/nginx;
    proxy_set_header X-Original-URL $scheme://$http_host$request_uri;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_pass_request_body off;
    proxy_set_header Content-Length "";
}

error_page 401 403 = @tinyauth_login;
location @tinyauth_login {
    return 302 $tinyauth_location;
}
```

### 9.2 多个业务服务

同一 hostname 下可以有多个业务前缀，Tinyauth 仍然只占 `/sso`：

```nginx
location /app1/ {
    auth_request /_tinyauth;
    # auth_request_set / proxy_set_header Remote-* ...
    proxy_pass http://app1:8080;
}

location /app2/ {
    auth_request /_tinyauth;
    # auth_request_set / proxy_set_header Remote-* ...
    proxy_pass http://app2:8080;
}
```

说明：

- `/_tinyauth` 只定义一次，所有受保护 location 共用；
- `/sso` 保留给 Tinyauth，业务路径不要占用；
- 会话和 Cookie 在同一 host 下自动共享；
- 每个业务应用必须支持运行在自己的子路径下（业务侧约束）；
- ACL 注意：Tinyauth 的静态 `apps` 配置按 domain 匹配，多个同域配置会报 `domain matched multiple apps`。如果需要按业务路径区分用户/组权限，使用一个域名配置 + `path.allow` / `path.block` 来区分。

### 9.3 部署配置

`deploy/docker-compose.tinyauth.yml`：

```yaml
environment:
  TINYAUTH_APPURL: https://your-domain.com
  TINYAUTH_BASE_PATH: /sso
```

新增 `deploy/nginx/tinyauth.sso.conf` 作为单域名 `/sso` 模式的参考配置。

文档更新：

- 构建与部署指导增加「单域名 + 子路径」章节；
- 明确 `TINYAUTH_APPURL` 只填 origin；
- 说明 `/sso` 前缀必须是业务服务未占用的路径。

## 10. 兼容性与安全

- `TINYAUTH_BASE_PATH` 为空时：
  - runtime AppURL 与现在一致；
  - Vite `base: "./"` 在根路径下仍能正确解析资源；
  - index.html 注入 `<base href="/">` 和空字符串；
  - 现有部署不需要改配置。
- Cookie：
  - Tinyauth 目前设置 `Path=/`，Cookie 对同一 host 的业务路径可见，这是预期行为；
  - Cookie 域名仍由 `GetCookieDomain` 根据 hostname 计算，与 base path 无关。
- 安全：
  - Tinyauth 和 PostgreSQL 仍不发布端口；
  - `/sso` 只由 Nginx 转发；
  - `/_tinyauth` 使用 `internal`，客户端不可直接访问；
  - `/sso` 路径必须确认未被业务占用。

## 11. 测试

### 11.1 后端

- `NormalizeBasePath` 表驱动测试：
  - `""`、`"/"` → `""`
  - `"sso"` → `"/sso"`
  - `"/sso/"` → `"/sso"`
  - `"/a/b/"` → `"/a/b"`
  - 非法：`"../x"`、`"/a//b"`、`"/a?b"`、`"/a#b"`、`"/a\\b"`
- `ComposeAppURL`：
  - `https://example.com` + `/sso` → `https://example.com/sso`
  - 空前缀 → 原 origin
- AppURL 带路径 → 启动错误。
- `TINYAUTH_BASE_PATH` 别名：
  - 只设置别名时，等价于 `TINYAUTH_BASEPATH`；
  - 两者同时存在时，优先使用 `TINYAUTH_BASEPATH`。
- UI 中间件：
  - `GET /login` 返回的 HTML 包含 `<base href="/sso/">` 和 `window.__TINYAUTH_BASE_PATH__ = "/sso";`；
  - base path 为空时包含 `<base href="/">` 和空字符串；
  - `assets/` 静态文件仍正常返回。
- OIDC + base path → 启动错误。

### 11.2 前端

- `pnpm run build` 成功；
- `pnpm run lint` 通过；
- 检查构建产物 `index.html` 的脚本/样式使用相对路径。

### 11.3 手工/端到端

- `TINYAUTH_BASE_PATH=/sso`：
  - 访问 `https://domain/sso/login`，页面资源和 API 都在 `/sso` 下；
  - 登录、TOTP、回跳业务页面；
  - 业务路径 `/` 受保护；
  - Cookie 正常携带。
- `TINYAUTH_BASE_PATH` 为空：
  - 根路径登录流程与改造前一致。

## 12. 风险

| 风险 | 缓解 |
|---|---|
| 前端遗漏绝对路径 | 按第 8.5 节清单逐项修改，`grep window.location` 复查 |
| Vite `base: "./"` 影响动态 chunk/CSS | 构建后检查产物，手工验证根路径和 `/sso` |
| 注入后的 index.html 被缓存 | 沿用 15 分钟缓存；修改前缀后重启并等待缓存过期或强制刷新 |
| 业务占用 `/sso` | 上线前确认；必要时改前缀并同步 Nginx |
| OIDC Provider 不可用 | 启动时报错，避免静默错误 |
| OAuth 登录未验证 | 启动告警，文档注明范围 |
| 修改 base path 需重启 | 文档说明 |

## 13. 验收标准

- [ ] `TINYAUTH_BASE_PATH=/sso` 时，`/sso/login`、静态资源、API、TOTP、回跳、ForwardAuth 全部正常。
- [ ] 业务服务保持在 `/`，无需修改。
- [ ] `TINYAUTH_BASE_PATH` 为空时，根路径行为不回归。
- [ ] `go test ./...`、`go vet ./...`、`pnpm run build`、`pnpm run lint` 通过。
- [ ] 文档和 `deploy/` 配置已更新。