# BidFlow 项目设计

BidFlow 是一个 ToC 实时加价竞拍平台。卖家发布拍品，买家使用站内虚拟余额出价。系统冻结领先出价、释放被反超者的资金，到期自动结算并生成唯一成交单。浏览器可以分别连接两个 API 实例，并看到同一场拍卖的已确认出价、逐笔历史和价格曲线。

## 系统架构

```mermaid
flowchart LR
    Web[React 浏览器] <-->|同域 REST 与 SSE| Proxy[前端代理]
    Proxy <--> APIA[go-zero API A]
    Proxy <--> APIB[go-zero API B]
    APIA <-->|会话与实时订阅| Redis[(共享 Redis)]
    APIB <-->|会话与实时订阅| Redis
    APIA -->|GORM| MySQL[(共享 MySQL)]
    APIB -->|GORM| MySQL
    Worker[Go Worker] -->|结算与 Outbox| MySQL
    Worker -->|发布已提交事件| Redis
    APIA -->|S3| Media[(SeaweedFS)]
    APIB -->|S3| Media
```

代理把请求分发到任意 API 实例。两个实例从共享 Redis 读取登录态，分别维护本机的 SSE 连接。出价在 MySQL 提交后，Worker 将 Outbox 事件发布到 Redis，两个 API 实例各自向本机订阅者推送。

## 技术栈与目录

| 模块 | 选型与职责 |
| --- | --- |
| Go API | go-zero REST，使用 `bidflow.api` 和 goctl 管理路由、请求类型和 handler。登录使用同域 Cookie 和共享 Redis Session |
| Go Worker | 与 API 共用 Go 模块和业务代码，可独立运行到期结算和 Outbox 发布 |
| 数据库 | GORM + MySQL InnoDB。Goose 管理版本化 SQL 迁移，定义表、索引和约束。出价和结算通过 GORM 显式开启事务，用 `clause.Locking` 设置行锁，并在锁内单独读取数据库 UTC 时间 |
| Redis | 保存登录 Session，按用户和场次限流，使用 Pub/Sub 向各 API 实例广播已提交的事件 |
| 实时通道 | go-zero SSE 路由，浏览器使用原生 EventSource。出价序号重放和场次快照从 MySQL 读取 |
| 媒体 | SeaweedFS 的 S3 接口和持久卷保存商品图与头像，Go 使用 AWS SDK for Go v2 |
| 前端 | Vite、React、TypeScript、React Router Data Mode、pnpm、Kumo UI（`@cloudflare/kumo`）、Tailwind CSS v4 和 Recharts |
| 本地部署 | Docker Compose 运行 MySQL、Redis、SeaweedFS、两个 API 实例、Worker 和同源前端代理。两个 API 实例各自暴露一个本地端口 |

goctl 版本与 go-zero 依赖一起固定。SSE 路由采用 `sse: true`，显式写入 `event`、`id` 和 `data` 字段。前端代理关闭 SSE 响应缓冲，逐条转发事件。出价、发布、上传等请求使用各自的超时。GORM 事务内所有读写共用同一个事务句柄。[go-zero SSE 路由](https://go-zero.dev/reference/api-dsl/route-sse/) · [GORM 行锁](https://gorm.io/docs/advanced_query.html) · [GORM 事务](https://gorm.io/docs/transactions.html)

`server/migrations/` 保存版本化 SQL。Compose 的 `migrate` 服务在 MySQL 就绪后执行 `goose up`，应用尚未执行的迁移，成功后退出。在仓库根目录可用 `docker compose run --rm migrate` 启动迁移。部署时先完成迁移，再启动两个 API 实例和 Worker。[Goose 文档](https://github.com/pressly/goose)

Kumo 用于表单、按钮、弹窗、状态和钱包列表。Tailwind 配置扫描 Kumo 的分发文件，使用 Kumo 的语义颜色，React 根节点建立独立的堆叠上下文。Recharts 绘制阶梯曲线，悬停展示公开昵称、UTC 转本地的时间与价格。[Kumo 安装文档](https://kumo-ui.com/installation/) · [Recharts 阶梯线](https://recharts.github.io/en-US/api/Line/)

```text
server/
  cmd/api/             go-zero API 入口和 .api 规格
  cmd/worker/          结算和 Outbox 入口
  internal/           共享业务、GORM 数据访问、媒体和 SSE
  migrations/         Goose 版本化 SQL
web/                  Vite 应用和 pnpm 锁文件
deploy/               代理配置与 K8s 清单
compose.yaml           本地测试依赖
```

## 登录与 Redis Session

1. `POST /api/auth/login` 根据 MySQL 中的用户与密码哈希验证登录。成功后生成新的随机会话令牌，将令牌的 SHA-256 摘要用作 Redis 键 `bidflow:session:<digest>`，值为用户 ID。Redis 在写入时同时设置 TTL，默认固定为 24 小时，可配置。
2. API 将原始令牌设在 `HttpOnly`、`SameSite=Lax` 的同域 Cookie 中，生产环境通过 HTTPS 并设置 `Secure`。Cookie 的期限与 Redis TTL 对齐。两个实例的 go-zero 鉴权中间件读同一个 Redis，用令牌摘要查到当前用户，写请求校验同源 `Origin`。
3. `POST /api/auth/logout` 删除 Redis Session 并清除 Cookie，退出从任一 API 实例生效。记录缺失或已过期时，受保护接口返回 `401`。Redis 查询故障时，登录、退出和受保护接口返回 `503`，待 Redis 恢复后重试。
4. 大厅、公开竞拍详情和公开 SSE 流允许访客访问。Redis 会话读取暂时不可用时，公开详情按访客展示。出价、发布、上传、钱包和成交记录必须通过鉴权。Redis 限流调用单独失败、会话仍可验证时，出价限流降级为有界的进程内保护。

## 媒体接入

前端登录后以 multipart 向 Go 上传商品图或头像。Go 限制请求大小，校验图片格式，为对象分配不可变 key，然后通过 S3 接口写入 SeaweedFS。MySQL 保存对象 key、归属和必要元数据。商品发布和头像更新时校验上传记录归属。页面使用同源媒体 URL 读取图片，SeaweedFS 的管理入口和写入凭据由服务端配置。图片上传与出价、结算事务独立。[SeaweedFS S3 接口](https://github.com/seaweedfs/seaweedfs#the-most-complete-s3-api)

## 事务与实时链路

- MySQL 保存用户、拍卖、出价、钱包、冻结明细、流水、订单、Outbox 和媒体记录。金额使用整数最小单位，时间用 UTC。持久化场次状态为 `OPEN`、`SOLD`、`UNSOLD`，展示状态由当前时间、起止时间及业务状态派生。
- 出价先锁场次行，再使用 `(auction_id, bidder_id, request_id)` 查已成功的出价。同键同金额返回原结果，同键不同金额返回冲突。新出价按用户 ID 升序锁涉及的钱包，再读取数据库时间判断 `starts_at <= now < end_at`。限流、媒体和 Redis 调用都在事务外。
- 有效出价在一个事务内处理资金、出价、最高价和 Outbox。换人时冻结新领先者全额并解冻上一位领先者，同一领先者加价只补差额。每场只保留一份有效冻结。结拍采用同一加锁顺序，根据冻结款扣减买家并给卖家入账，写双方流水、唯一订单和终态事件。无人出价时写流拍状态。重复结算安全返回。
- 每笔成功出价递增连续的 `bid_seq`。出价和状态变化递增 `version`。详情首屏在同一个只读数据库快照内读取最近 50 笔和水位，曲线查询以上述水位作为 `through`。公开数据使用昵称快照和场次内公开身份。钱包、冻结、流水和订单按登录用户授权。
- Worker 用 MySQL 领取租约重试发布 Outbox。Redis 将事件发给两个 API 实例，各实例只推送给本机对应场次的有界队列。SSE handler 先登记，再按 `after` 或 `Last-Event-ID` 从 MySQL 补发。出价帧的 `id` 只使用 `bid_seq`，状态帧带 `version`。跳号从主库补齐，超出续传上限后重新读取首屏。
- SSE 用心跳保持连接。前端按 `bid_seq` 去重，按 `version` 应用场次状态，使用服务端时间校准倒计时。场次级水位检查补救最后一条 Redis 消息丢失，数据库检查按场次合并。Redis 重新订阅时向本机连接发送重同步信号。

