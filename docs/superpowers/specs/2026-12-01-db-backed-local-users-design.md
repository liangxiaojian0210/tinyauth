# 设计：本地用户迁移到数据库存储

- 日期：2026-12-01
- 分支：`feat/db-backed-local-users`
- 状态：待评审

## 1. 背景

当前 Tinyauth 的本地用户名/密码用户来自配置（`auth.users` 或 `auth.usersFile`），启动时解析为 `RuntimeConfig.LocalUsers`，后续登录、TOTP、OIDC claims 都从这份内存数据读取。

本次改动将本地用户迁移到数据库：

- 主要部署环境为 PostgreSQL，但要求 `sqlite` / `postgres` / `memory` 三种驱动行为一致；
- 用户由运维通过 SQL 直接维护（纯 SQL 管理），不新增管理 API 或界面；
- 用户数据在每次请求时实时读取，SQL 变更无需重启；
- 配置中的 `auth.users` / `auth.usersFile` 完全忽略。

该改动与上游「数据库不存储运行必需数据」的哲学冲突，仅在本 fork 中维护，不提交上游。

## 2. 目标

1. 新增 `users` 表，存储用户名、bcrypt 密码哈希、TOTP 密钥、用户属性、禁用标记。
2. `AuthService` 的本地用户查询全部改为读取数据库。
3. SQL 增删改用户后立即生效（无需重启）。
4. 保留现有登录、会话、TOTP、ACL、OIDC claims 行为。
5. 三种数据库驱动都实现用户存储能力。
6. 测试、迁移、生成代码与文档同步更新。

## 3. 非目标

- 不提供用户管理 REST API 或前端页面；
- 不提供密码自助重置；
- 不自动从配置导入用户；
- 不引入缓存层（按用户选择，实时查询）；
- 不支持 MySQL；
- 不改变会话表结构或 Cookie 机制；
- 不改变 LDAP / OAuth / Tailscale 的既有逻辑。

## 4. 关键决策

| 决策 | 选择 | 理由 |
|---|---|---|
| 用户管理方式 | 纯 SQL | 改动最小；运维直接维护数据库 |
| 驱动范围 | sqlite + postgres + memory | 保持 `repository.Store` 接口统一，符合现有生成流程 |
| 读取时机 | 每次请求实时查询 | SQL 变更立即生效 |
| 配置用户 | 完全忽略并告警 | 避免双数据源 |
| 服务层结构 | `AuthService` 直连 `repository.Store` | 不引入不必要的抽象层 |
| Local 登录提供者 | 始终展示 | 用户可能随时通过 SQL 插入，不依赖启动时数量 |
| 账号禁用 | `disabled` 列 | 纯 SQL 下比删除更易恢复，且能立即失效会话 |

## 5. 数据模型

### 5.1 表结构

SQLite 迁移 `internal/assets/migrations/sqlite/000012_local_users.up.sql`：

```sql
CREATE TABLE IF NOT EXISTS "users" (
    "username"      TEXT    NOT NULL PRIMARY KEY,
    "password_hash" TEXT    NOT NULL,
    "totp_secret"   TEXT    NOT NULL DEFAULT '',
    "attributes"    TEXT    NOT NULL DEFAULT '{}',
    "disabled"      BOOLEAN NOT NULL DEFAULT 0
);
```

PostgreSQL 迁移 `internal/assets/migrations/postgres/000004_local_users.up.sql`：

```sql
CREATE TABLE "users" (
    "username"      TEXT    NOT NULL PRIMARY KEY,
    "password_hash" TEXT    NOT NULL,
    "totp_secret"   TEXT    NOT NULL DEFAULT '',
    "attributes"    TEXT    NOT NULL DEFAULT '{}',
    "disabled"      BOOLEAN NOT NULL DEFAULT FALSE
);
```

对应 down 迁移执行 `DROP TABLE IF EXISTS "users";`。

### 5.2 字段语义

| 字段 | 说明 |
|---|---|
| `username` | 主键；精确匹配、区分大小写，与现有配置行为一致 |
| `password_hash` | bcrypt 哈希，与 `tinyauth user create` 输出格式一致 |
| `totp_secret` | Base32 TOTP 密钥；空字符串表示未启用 TOTP |
| `attributes` | JSON 文本，映射 `model.UserAttributes`；解析失败时记日志并按空值处理，不阻断登录 |
| `disabled` | 为 true 时该用户不可登录，已有会话在下一次请求失效 |

`attributes` 使用 TEXT 而非 JSONB，以保持三种驱动一致，避免 SQLC 类型转换差异。数据库层的 JSON 校验不是本次目标。

## 6. Repository 层

### 6.1 共享类型

在 `internal/repository/models.go` 增加：

```go
type User struct {
    Username     string
    PasswordHash string
    TotpSecret   string
    Attributes   string
    Disabled     bool
}

type CreateUserParams struct {
    Username     string
    PasswordHash string
    TotpSecret   string
    Attributes   string
    Disabled     bool
}
```

字段顺序和名称必须与 SQLC 生成结构一致，以便 `store.go` 包装层做结构体转换。

### 6.2 Store 接口

在 `internal/repository/store.go` 增加：

```go
// Users
GetUserByUsername(ctx context.Context, username string) (User, error)
CreateUser(ctx context.Context, arg CreateUserParams) (User, error)
```

语义：

- `GetUserByUsername` 返回用户记录（包括 `disabled=true`）；不存在返回 `repository.ErrNotFound`。是否允许登录由 `AuthService` 判定：`GetLocalUser` 将禁用用户映射为 `ErrUserNotFound`，`SearchUser` 遇到禁用用户直接返回 `ErrUserNotFound`，不会回退到 LDAP；
- `CreateUser` 供测试和将来的 CLI 使用，生产登录流程不调用；用户名重复时返回错误（与主键约束一致）。

不提供 `CountUsers`：store 包装生成器目前只支持返回驱动结构体的方法，基本标量返回值会被错误地按 void 生成；当前也没有必须统计用户数的业务需求。

### 6.3 SQL 与生成

新增文件：

- `sql/sqlite/user_schemas.sql`、`sql/sqlite/user_queries.sql`
- `sql/postgres/user_schemas.sql`、`sql/postgres/user_queries.sql`

查询（各驱动使用自己的占位符语法）：

```sql
-- name: GetUserByUsername :one
SELECT username, password_hash, totp_secret, attributes, disabled
FROM users
WHERE username = ? AND disabled = FALSE;

-- name: CountUsers :one
SELECT COUNT(*) FROM users WHERE disabled = FALSE;

-- name: CreateUser :one
INSERT INTO users (username, password_hash, totp_secret, attributes, disabled)
VALUES (?, ?, ?, ?, ?)
RETURNING username, password_hash, totp_secret, attributes, disabled;
```

执行：

```bash
make sql
make gen
```

禁止手改 SQLC 与 store 生成文件。

### 6.4 memory 驱动

在 `internal/repository/memory/` 增加：

- `Store.users map[string]repository.User`
- `user_queries.go` 实现两个方法，使用现有 `sync.RWMutex`；
- 禁用用户不参与查询，与 SQL 语义一致；
- 重复创建同名用户返回错误，与 SQL 主键约束一致。

## 7. Service 层

### 7.1 签名变更

`internal/service/auth_service.go`：

```go
func (auth *AuthService) GetLocalUser(ctx context.Context, username string) (*model.LocalUser, error)

func (auth *AuthService) SearchUser(ctx context.Context, username string) (*model.UserSearch, error)

func (auth *AuthService) CheckUserPassword(ctx context.Context, search model.UserSearch, password string) error
```

### 7.2 行为

- `GetLocalUser`：
  1. 调用 `lookupLocalUser`，内部查询 `queries.GetUserByUsername(ctx, username)`；
  2. `ErrNotFound` 返回 `ErrUserNotFound`；`disabled=true` 返回 `ErrUserDisabled`，`GetLocalUser` 再映射为 `ErrUserNotFound`；
  3. 其他错误原样返回；
  4. 将 `repository.User` 映射为 `model.LocalUser`；
  5. 解析 `attributes` JSON；失败时记录日志并使用空 `UserAttributes`。
- `SearchUser`：
  1. 先查本地用户；命中返回 `model.UserLocal`；
  2. 本地用户已禁用时直接返回 `ErrUserNotFound`，不进入 LDAP 分支；
  3. 未命中原逻辑走 LDAP；
  4. 数据库错误向上返回，不静默降级到 LDAP。
- `CheckUserPassword`：
  1. 本地用户查库并 `bcrypt.CompareHashAndPassword`；
  2. LDAP 分支保持不变。
- 删除 `LocalAuthConfigured()`。
- `calculateLockdownLimit()` 不再统计本地用户数（按 0 处理，保留 256 下限）；LDAP 用户计数保持原逻辑。

### 7.3 RuntimeConfig

删除 `RuntimeConfig.LocalUsers` 字段，杜绝第二数据源。

## 8. Bootstrap 与调用方

### 8.1 `internal/bootstrap/app_bootstrap.go`

- 删除 `utils.GetUsers` 解析与 `runtime.LocalUsers` 赋值；
- 若 `config.Auth.Users` 非空或 `UsersFile` 非空，打印一次警告：
  `local users from config are ignored; insert users into the database instead`；
- 本地登录提供者无条件加入 `ConfiguredProviders`；
- 保留「至少一个认证提供者」的校验。

### 8.2 调用方

| 文件 | 变更 |
|---|---|
| `internal/controller/user_controller.go` | `SearchUser` / `GetLocalUser` / `CheckUserPassword` 传 `c.Request.Context()` |
| `internal/middleware/context_middleware.go` | 同上，使用 `c.Request.Context()` |
| `internal/controller/oidc_controller.go` | 无直接调用；OIDC claims 继续通过 context 获取 |
| `internal/bootstrap/service_bootstrap.go` | 无接口变化；AuthService 依赖 Store 已存在 |

### 8.3 错误与失效语义

- 数据库不可用：本地登录返回 500；会话校验失败，用户视为未认证；
- 用户被删除或 `disabled=true`：下一次请求 `GetLocalUser` 返回 `ErrUserNotFound`，会话失效；
- 用户密码或属性修改：下一次登录/请求立即使用新值。

## 9. CLI

- `tinyauth user create`：保留 bcrypt 生成逻辑，将原先的「配置/环境变量」输出替换为 SQL 示例（配置用户已失效，继续输出会误导）：

```sql
INSERT INTO users (username, password_hash, totp_secret, attributes, disabled)
VALUES ('alice', '$2a$10$...', '', '{}', false);
```

- `tinyauth totp generate`：输出提示将生成的密钥写入 `users.totp_secret`。
- `tinyauth user verify`：保持现状（校验传入的 `username:hash:totp` 字符串，不读配置）。

### 9.1 清理

- `internal/utils/user_utils.go` 中的 `GetUsers` / `ParseUsers` 在配置用户移除后不再被生产代码使用；一并删除对应测试，避免死代码。
- 保留 `ParseUser`，CLI 的 `totp generate` 与 `user verify` 仍在使用。
- 配置结构体中的 `Auth.Users` / `Auth.UsersFile` 字段保留，用于接收旧配置并给出警告，不删除字段以免旧配置文件解析报错。

## 10. 测试

### 10.1 更新

- `internal/test/test.go`：不再构造 `RuntimeConfig.LocalUsers`；提供辅助函数向 memory store 播种测试用户；
- `internal/middleware/context_middleware_test.go`：改用 store 播种；
- 所有调用 `GetLocalUser` / `SearchUser` / `CheckUserPassword` 的测试补 `context.Background()`。

### 10.2 新增

- memory 驱动 users 方法：创建、查询、禁用、重复创建；
- 登录成功（数据库用户）；
- 用户不存在；
- `disabled=true` 无法登录；
- 删除用户后已有会话失效；
- TOTP 流程从数据库读取密钥；
- attributes 正确进入 context / OIDC userinfo；
- 配置用户被忽略并产生警告。

### 10.3 验证命令

```bash
make sql
make gen
make test
make vet
make fmt
```

如涉及并发访问 memory store，补充 `make test-race`。

## 11. 文档

更新 `docs/tinyauth-nginx-postgres-runbook.md`：

- 删除用户文件相关内容与挂载；
- 增加 SQL 建用户、改密、禁用、删除示例；
- 说明数据库包含密码哈希与 TOTP 密钥，需限制访问并纳入备份；
- 说明配置用户已被忽略；
- 说明数据库不可用时本地登录不可用。

## 12. 上线与回滚

### 上线

1. 合并代码并构建新镜像；
2. 启动时自动执行迁移，创建 `users` 表；
3. 执行 SQL 插入首个用户；
4. 直接登录验证，无需重启。

### 回滚

1. 回退镜像到旧版本；
2. 旧版本不会读取 `users` 表，需恢复配置用户后才能本地登录；
3. `users` 表可保留，不影响旧版本运行。

## 13. 风险

| 风险 | 缓解 |
|---|---|
| 每请求一次数据库查询 | 当前规模可接受；后续可加短 TTL 缓存 |
| 数据库成为高敏感资产 | 限制网络访问、最小权限、备份加密 |
| `attributes` 非法 JSON | 解析失败仅记日志，按空属性处理 |
| 与上游设计冲突 | 仅在 fork 分支维护，不提交上游 |
| 首次部署无用户 | 文档提供 INSERT 示例；Local 提供者始终展示 |
| 多实例部署 | 实时查库天然共享用户数据；限流缓存仍为单实例内存态（既有行为） |

## 14. 验收标准

- [ ] 三种驱动均可通过 store 读取用户；
- [ ] 配置用户不再生效，启动有警告；
- [ ] SQL 插入用户后可立即登录；
- [ ] 修改密码、禁用、删除用户后行为符合预期；
- [ ] TOTP、attributes、ACL、OIDC claims 无回归；
- [ ] `make sql` / `make gen` 生成无差异；
- [ ] `make test`、`make vet` 通过；
- [ ] 运维文档已更新。