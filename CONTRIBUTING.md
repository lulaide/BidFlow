# 开发与贡献指南

本文档提供 BidFlow 的本地启动方式、常用命令、环境变量说明、当前已实现 API 概览与开发进度。系统架构与详细设计请先阅读 [DESIGN.md](./DESIGN.md)。

## 环境要求

- **Docker Compose 全栈运行**：Docker 与 Docker Compose v2
- **本地源码开发**：Go `1.26+`、Node.js `22+`、`pnpm`（可通过 `corepack enable` 启用）

## 快速启动

### 方式一：Docker Compose 一键启动（推荐）

```bash
# 1. 复制环境变量配置（可选，compose.yaml 已提供本地默认值）
cp .env.example .env

# 2. 构建并启动全栈服务（自动执行 MySQL 迁移，启动 api-a、api-b、worker、web 与 nginx）
make up
```

启动完成后可通过以下入口访问：

| 服务 / 入口 | 地址 | 说明 |
| --- | --- | --- |
| 统一代理入口（前端 + API + 媒体） | `http://localhost:8080` | Nginx 反向代理，负载均衡到 `api-a` / `api-b` |
| API 实例 A 直连 | `http://localhost:18081` | 多实例一致性验证直连入口（如 `/healthz`） |
| API 实例 B 直连 | `http://localhost:18082` | 多实例一致性验证直连入口（如 `/healthz`） |
| SeaweedFS S3 API | `http://localhost:8333` | 默认桶 `bidflow-media` |

停止服务：

```bash
make down
```

### 方式二：本地混合开发

先使用 Docker 启动基础依赖并执行数据库迁移：

```bash
make deps-up   # 启动 mysql、redis、seaweedfs
make migrate   # 执行 server/migrations/*.up.sql
```

分别在终端中启动后端 API、Worker 与前端开发服务器：

```bash
# 终端 1：启动 Go API（默认监听 :8080）
make api-dev

# 终端 2：启动 Go Worker
make worker-dev

# 终端 3：安装依赖并启动前端（监听 :5173，自动将 /api、/media、/healthz 代理至 :8080）
cd web && pnpm install && pnpm dev
```

## 常用命令

### 根目录 Makefile

| 命令 | 说明 |
| --- | --- |
| `make up` | 构建并后台启动全栈容器 |
| `make down` | 停止并移除容器 |
| `make deps-up` | 仅启动 MySQL、Redis、SeaweedFS |
| `make migrate` | 执行数据库向上迁移 |
| `make migrate-down` | 回滚最近 1 个迁移版本 |
| `make api-dev` | 本地运行 Go API |
| `make worker-dev` | 本地运行 Go Worker |
| `make web-dev` | 本地运行前端 Vite 开发服务器 |
| `make test` | 运行 Go 后端单元测试（`go test ./...`） |

### 前端脚本（`web/` 目录）

```bash
pnpm dev           # 启动 Vite 开发服务器
pnpm build         # TypeScript 类型检查并构建生产产物
pnpm typecheck     # 仅执行 TypeScript 类型检查
pnpm format:check  # 检查 Prettier 代码格式
pnpm format        # 格式化前端代码
```

## 环境变量说明

基础部署变量可参考 [.env.example](./.env.example)，Go 服务支持的主要配置（定义于 `server/internal/config/config.go`）如下：

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `INSTANCE_ID` | `api-local` | 实例标识（`/healthz` 返回，便于区分 `api-a` / `api-b`） |
| `HTTP_ADDR` | `:8080` | API 监听地址 |
| `MYSQL_DSN` | `bidflow:bidflow@tcp(127.0.0.1:3306)/bidflow?charset=utf8mb4&parseTime=True&loc=UTC` | MySQL 连接串（强制 UTC） |
| `REDIS_ADDR` | `127.0.0.1:6379` | Redis 地址 |
| `REDIS_PASSWORD` | 空 | Redis 密码 |
| `REDIS_DB` | `0` | Redis 数据库编号 |
| `S3_ENDPOINT` | `http://127.0.0.1:8333` | SeaweedFS S3 地址 |
| `S3_BUCKET` | `bidflow-media` | 媒体存储桶名称 |
| `S3_ACCESS_KEY` | `bidflow` | S3 Access Key |
| `S3_SECRET_KEY` | `bidflowsecret` | S3 Secret Key |
| `S3_REGION` | `us-east-1` | S3 Region |
| `SESSION_TTL` | `24h` | 会话与 Cookie 有效期（Go duration 格式） |
| `COOKIE_SECURE` | `false` | 是否为会话 Cookie 开启 `Secure`（生产 HTTPS 应设为 `true`） |
| `ALLOWED_ORIGIN` | `http://localhost:8080,http://localhost:5173,http://localhost:18081,http://localhost:18082` | 写请求允许的同源列表（逗号分隔） |
| `INITIAL_BALANCE_FEN` | `1000000` | 新注册用户初始赠送余额（单位：分，默认 10000.00 元） |

## API 概览与当前开发进度

### 已实现接口与模块

- **基础设施与工程化**：MySQL 全量表结构与 `golang-migrate` 初始化迁移（`000001_init`）、Docker Compose 双 API + Nginx + SeaweedFS + Redis 编排、前端 Vite + React + Kumo UI 基础脚手架。
- **健康检查**：
  - `GET /healthz`、`GET /api/health` — 返回服务状态、`instance_id` 与服务端 UTC 时间 `server_now`。
- **认证与个人资料**（Cookie Session + Redis + Origin CSRF 校验）：
  - `POST /api/auth/register` — 用户注册并自动初始化钱包余额
  - `POST /api/auth/login` — 登录并签发 `HttpOnly` 会话 Cookie
  - `POST /api/auth/logout` — 跨实例销毁 Redis 会话并清除 Cookie
  - `GET /api/auth/me` — 获取当前登录用户信息与钱包概览
  - `PATCH /api/profile` — 更新个人资料与绑定头像
- **媒体上传**：
  - `POST /api/media/upload` — 校验登录态、体积上限与图片 Magic Bytes，上传至 SeaweedFS S3 并记录 `media_objects`。

### 规划与开发中模块

- 拍品发布、大厅列表、详情页与缓存回源（Cache-Aside + `singleflight`）
- 并发出价事务（行锁资金冻结/解冻、幂等 `request_id`、防狙击顺延）与钱包流水/成交单查询
- 多实例 SSE 实时推送 Hub、Redis Pub/Sub 广播与 Outbox 补发
- Worker 到期自动结算、Outbox 兜底与孤儿媒体清理
- 前端完整竞拍大厅、详情页阶梯价格曲线（Kumo Chart）、钱包与个人中心交互
- 并发抢拍压测脚本与 Kubernetes 部署清单（`deploy/k8s/`）
