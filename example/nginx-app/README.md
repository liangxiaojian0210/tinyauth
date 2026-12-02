# nginx-app

Express (Node) + React (Vite) 前后端示例，生产部署通过 **nginx 统一 80 端口**：路径 `/` 返回前端静态资源，`/api/*` 反向代理到 Node 后端。

## 项目结构

```
nginx-app/
├── backend/                # Express 后端（端口 3001，仅容器网络内）
│   ├── Dockerfile
│   └── src/server.js       # /api/health、/api/todos 增删查
├── frontend/               # React 19 + Vite 前端
│   ├── Dockerfile          # 多阶段：vite build → nginx 托管
│   └── src/                # App.jsx 调用 /api/todos
├── nginx/
│   └── default.conf        # 路径转发核心配置
└── docker-compose.yml      # 两个服务：frontend(nginx+静态资源, 80)、backend(node, 3001)
```

## 路径转发逻辑（nginx/default.conf）

- `/` → `/usr/share/nginx/html` 静态文件，未命中回退 `index.html`（SPA 路由兜底）
- `/api/` → `proxy_pass http://backend:3001`（compose 服务名）
- `/assets/` → 带 hash 的 vite 产物，长缓存 1 年

## 快速开始

### Docker 部署（推荐）

```bash
docker compose up -d --build
# 访问 http://localhost
```

### 本地开发

```bash
# 终端 1：后端
cd backend && npm install && npm run dev      # http://localhost:3001

# 终端 2：前端
cd frontend && npm install && npm run dev     # http://localhost:5173
# vite 已配置将 /api 代理到 3001，开发时无需处理跨域
```

## API

| 方法 | 路径 | 说明 |
|------|------|------|
| GET  | `/api/health` | 健康检查 |
| GET  | `/api/todos`  | 查询全部待办 |
| POST | `/api/todos`  | 新增（body: `{"title": "..."}`） |
| DELETE | `/api/todos/:id` | 删除指定待办 |
