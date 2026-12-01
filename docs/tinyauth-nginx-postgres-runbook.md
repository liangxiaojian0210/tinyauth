# Tinyauth 接入手册（已迁移）

单域名 + `/sso` 的构建与部署步骤已统一到 [build-and-deploy-guide.md](build-and-deploy-guide.md)。

- **当前环境**（一个 hostname/端口、Nginx 容器、业务在 `/app1/` 等路径）：使用上面的指南。
- 旧的「`auth.example.com` + `app.example.com`」子域名模式已归档到
  [legacy/tinyauth-nginx-postgres-runbook-subdomain.md](legacy/tinyauth-nginx-postgres-runbook-subdomain.md)，
  仅作历史参考，不适用于当前环境。