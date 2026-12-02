# ---- 前端构建 ----
FROM mirror.houlang.cloud/dh/node:22-alpine AS build
WORKDIR /app
COPY frontend/package.json frontend/package-lock.json* ./
RUN npm install --no-audit --no-fund
COPY frontend/ .
RUN npm run build

# ---- nginx 运行层：托管静态资源 + 转发 /api ----
FROM mirror.houlang.cloud/dh/nginx:1.27-alpine
COPY nginx/default.conf /etc/nginx/conf.d/default.conf
COPY nginx/tinyauth-auth.inc /etc/nginx/conf.d/tinyauth-auth.inc
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 80
