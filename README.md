# BidFlow

BidFlow 是一个面向 C 端的实时加价竞拍平台，采用 Go（Gin + GORM）后端、React（TypeScript + Vite + Kumo UI）前端、MySQL、Redis 与 SeaweedFS S3 对象存储构建。系统支持多 API 实例水平扩展，通过数据库事务行锁保障资金与出价强一致，并结合 Redis Pub/Sub 与数据库 Outbox 实现低延迟 SSE 实时推送与断线重放。

## 核心特性

- **强一致资金与竞拍事务**：所有金额以整数“分”存储，通过统一加锁顺序（先锁 `auctions`，再按 `user_id ASC` 锁 `wallets`）消除死锁；结合 MySQL 8 生成列单场唯一冻结约束、出价幂等键（`request_id`）、防狙击延时（Soft-Close）与到期自动结拍成单。
- **Redis 五大实战与分级降级**：热点拍品详情采用 Cache-Aside + `singleflight` 防击穿 + 空值防穿透；实时竞拍热榜采用 `ZSET` + Redis 6.2+ `ZADD GT` 单调更新；出价限流采用 Redis Lua 滑动窗口并在异常时降级为 `x/time/rate` 有界本地令牌桶；共享 Session 异常时写接口快速 `503`、公开页降级访客态。
- **多实例低延迟 SSE 推送**：内置 `api-a`（`:18081`）/ `api-b`（`:18082`）双实例与 Nginx 反向代理；事务提交后 Fast-Path 广播至 Redis Pub/Sub，同时以 `auction_events` 兼作 Outbox（Worker `FOR UPDATE SKIP LOCKED` 兜底补发）与 `Last-Event-ID` 断点重放日志，支持 `singleflight` 跳号补洞与有界队列慢消费者保护。
- **可观测性与读写分离媒体**：原生暴露 `/healthz`（Liveness）、`/readyz`（Readiness）与 Prometheus `/metrics`（按 `c.FullPath()` 防高基数）；上传经 Go API 校验 Magic Bytes 写入 SeaweedFS S3，`/media/*` 读取由 Nginx 直连反代缓存，Worker 定时 GC 孤儿文件。
- **独立演示机器人与压测验收**：可选外部模块 `tools/demobot/` 通过真实 REST API 自动补发拍品与模拟多人抢拍，让公开演示站持续鲜活；内置 `scripts/loadtest/` k6 压测脚本与 `reconcile.sql` 资金守恒核验。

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
| 代理与编排 | Nginx 1.27、Docker Compose、`deploy/k8s/` Kubernetes 清单 |

## 快速开始

```bash
# 1. 启动全栈服务（MySQL / Redis / SeaweedFS / migrate / api-a / api-b / worker / web / nginx）
make up
# 访问统一入口：http://localhost:8080 （直连双实例端口：:18081 / :18082）

# 2. 启动带实时演示机器人的全栈服务（自动发布拍品、持续随机加价、实时驱动热榜与曲线）
make demo-up

# 3. 运行 Go 集成与并发测试
make test

# 4. 运行 k6 压测与压测后 MySQL 资金守恒对账
make bench-read
make bench-bid
make reconcile
```

## 相关文档

- [系统设计文档（DESIGN.md）](./DESIGN.md)：架构设计、数据模型、并发事务、SSE 协议、可观测性与验收指标
- [开发与贡献指南（CONTRIBUTING.md）](./CONTRIBUTING.md)：本地启动、常用命令、环境变量说明与开发规范
- [前端说明文档（web/README.md）](./web/README.md)：Feature-Sliced 目录约定、API 层与 Kumo UI 规范
- [Kubernetes 部署说明（deploy/k8s/README.md）](./deploy/k8s/README.md)：集群迁移 Job、双副本 API、SSE Ingress 与可选演示机器人部署
