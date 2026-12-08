# BidFlow

BidFlow 是一个面向 C 端的实时加价竞拍平台，采用 Go（Gin + GORM）后端、React（TypeScript + Vite + Kumo UI）前端、MySQL、Redis 与 SeaweedFS S3 对象存储构建。系统支持多 API 实例水平扩展，通过数据库事务行锁保障资金与出价强一致，并结合 Redis Pub/Sub 与数据库 Outbox 实现低延迟 SSE 实时推送与断线重放。

## 核心特性

- **强一致资金与竞拍事务**：所有金额以整数“分”存储，通过统一加锁顺序（先锁 `auctions`，再按 `user_id ASC` 锁 `wallets`）消除死锁；支持出价幂等（`request_id`）、领先者资金冻结、被反超者实时解冻与到期自动结算。
- **多实例水平扩展与共享会话**：内置 `api-a` / `api-b` 双实例与 Nginx 反向代理，使用 Redis 存储 SHA-256 会话摘要，`HttpOnly` + `SameSite=Lax` Cookie 鉴权配合同源 `Origin` 校验防御 CSRF，并支持多实例独立端口直连验证。
- **低延迟与可靠的实时事件流**：事务提交后经 Redis Pub/Sub Fast-Path 毫秒级广播，同时以 `auction_events` 表作为可靠 Outbox 与 SSE 重放源，支持统一事件序号 `seq`、`Last-Event-ID` 断点续传与慢消费者保护。
- **读写分离的媒体链路**：图片上传经 Go API 完成鉴权、体积限制与 Magic Bytes 文件头校验后写入 SeaweedFS S3；`/media/*` 读取由 Nginx 直接反代 SeaweedFS 并启用长效不可变缓存。

## 系统架构

```mermaid
flowchart LR
    Web[React 前端] <-->|同域 REST / SSE| Proxy[Nginx 反向代理 :8080]
    Proxy -->|/media 只读缓存| Media[(SeaweedFS S3 :8333)]
    Proxy <-->|/api 与 /sse| APIA[Go API A :18081]
    Proxy <-->|/api 与 /sse| APIB[Go API B :18082]
    APIA <-->|Session / 限流 / PubSub| Redis[(Redis :6379)]
    APIB <-->|Session / 限流 / PubSub| Redis
    APIA -->|GORM 事务与回源| MySQL[(MySQL 8.4 :3306)]
    APIB -->|GORM 事务与回源| MySQL
    APIA -->|S3 上传| Media
    APIB -->|S3 上传| Media
    Worker[Go Worker] -->|到期结算 / Outbox / 媒体 GC| MySQL
    Worker -->|补发事件| Redis
    Worker -->|清理孤儿对象| Media
```

## 技术栈

| 模块 | 技术选型 |
| --- | --- |
| 后端 API / Worker | Go 1.26、Gin、GORM、`log/slog`、AWS SDK for Go v2 |
| 数据库与迁移 | MySQL 8.4（InnoDB，UTC 时区）、`golang-migrate` |
| 缓存、会话与广播 | Redis 7（`go-redis/v9`） |
| 对象存储 | SeaweedFS（兼容 S3 API） |
| 前端 | React 19、TypeScript、Vite 6、React Router 7、Tailwind CSS v4、`@cloudflare/kumo`、ECharts 6、pnpm |
| 代理与编排 | Nginx 1.27、Docker Compose（`deploy/k8s/` 预留 Kubernetes 清单） |

## 相关文档

- [系统设计文档（DESIGN.md）](./DESIGN.md)：架构设计、数据模型、并发事务、SSE 协议与验收指标
- [开发与贡献指南（CONTRIBUTING.md）](./CONTRIBUTING.md)：本地启动、常用命令、环境变量说明、API 概览与开发进度
