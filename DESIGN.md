# BidFlow 项目设计

BidFlow 是一个面向 C 端的实时加价竞拍平台。卖家发布拍品，买家使用站内虚拟余额出价；系统在事务内完成领先者资金冻结、被反超者资金实时释放、到期自动结算并生成唯一成交单。前端可分别直连两个 API 实例或经由同域代理访问，实时看到一致的出价记录、状态流转与阶梯价格曲线。

## 系统架构

```mermaid
flowchart LR
    Web[React 浏览器] <-->|同域 REST 与 SSE| Proxy[Nginx 反向代理]
    Proxy -->|/media 只读缓存| Media[(SeaweedFS S3)]
    Proxy <-->|/api 与 /sse| APIA[Go API A - Gin]
    Proxy <-->|/api 与 /sse| APIB[Go API B - Gin]
    APIA <-->|缓存 / 热榜 / Session / 限流 / 广播| Redis[(共享 Redis)]
    APIB <-->|缓存 / 热榜 / Session / 限流 / 广播| Redis
    APIA -->|GORM 事务与回源| MySQL[(共享 MySQL)]
    APIB -->|GORM 事务与回源| MySQL
    APIA -->|S3 上传| Media
    APIB -->|S3 上传| Media
    Worker[Go Worker] -->|到期结算 / Outbox 补发 / 媒体 GC| MySQL
    Worker -->|补发事件| Redis
    Worker -->|清理孤儿对象| Media
```

- **水平扩展与共享状态**：代理将请求分发到任意 API 实例；两个实例各自暴露独立本地端口用于多实例一致性验证，共享 Redis 登录态，各自维护本机 SSE 订阅者。
- **读写分离的媒体链路**：上传走 Go API 做鉴权、大小与文件头校验；读取 `/media/*` 由 Nginx 直接反代 SeaweedFS 并启用不可变缓存，不占用 API 连接。
- **低延迟与最终一致并存**：事务提交后由 API/Worker 立即触发 Fast-Path 推送到 Redis（毫秒级触达），同时以数据库 `auction_events` 作为可靠 Outbox 与断线重放源，Worker 仅兜底补发未发布事件。

## 技术栈选型

| 模块 | 选型与职责 |
| --- | --- |
| Go API | **Gin** + Go `log/slog` + Prometheus `/metrics`，作为极薄的 HTTP/SSE 传输层，负责路由、参数校验、Cookie Session 鉴权、Origin 防 CSRF、探针与优雅停机 |
| Go Worker | 与 API 共享 `internal/model` 和 `internal/service` 业务层，独立运行到期结算、Outbox 兜底补发、孤儿媒体清理并暴露独立内部 `/metrics` |
| 数据库与迁移 | **GORM + MySQL InnoDB** + **golang-migrate**（官方 `migrate/migrate` 镜像执行版本化 `.up.sql` / `.down.sql`）。显式开启事务并用 `clause.Locking` 加行锁，时间统一取数据库 UTC |
| Redis | 热点拍品读缓存（Cache-Aside + `singleflight` 防击穿 + 空值防穿透）、实时竞拍热榜（`ZSET` + `ZADD GT`）、共享登录 Session、Lua 分布式限流（含进程内降级）以及跨实例事件广播 Pub/Sub |
| 实时推送 | Gin 原生 SSE（`text/event-stream` + `http.Flusher`），前端使用原生 `EventSource`；统一事件序号支持断点续传与跳号合并回查 |
| 媒体存储 | **SeaweedFS S3 API**（AWS SDK for Go v2），通过 `ObjectStore` 接口抽象 |
| 前端 | Vite、React、TypeScript、React Router Data Mode、pnpm、Kumo UI（`@cloudflare/kumo`，含内置 `Chart` + `echarts/core`）、Tailwind CSS v4 |
| 本地与部署 | Docker Compose 编排 MySQL、Redis、SeaweedFS、`migrate`、API A/B、Worker 与 Nginx 代理；`deploy/k8s/` 提供对应部署清单 |

## 目录结构

采用 **扁平清晰分层** 组织后端，确保 `model` 与 `service` 零 Web 框架耦合，API 与 Worker 共享核心业务且可直接针对并发事务编写单测；前端按 feature 切片组织。

```text
BidFlow/
├── compose.yaml                  # 本地全栈编排（含 migrate 前置任务与双 API 实例）
├── Makefile                      # 迁移、测试、压测与本地启动快捷命令
├── deploy/
│   ├── nginx/                    # 同域路由、SSE 关闭缓冲、/media 缓存、A/B 独立入口
│   ├── seaweedfs/                # SeaweedFS S3 权限配置
│   └── k8s/                      # Deployment / Service / Migration Job 清单
├── scripts/
│   └── loadtest/                 # k6 热点读与并发抢拍压测脚本及资金对账校验
├── tools/
│   └── demobot/                  # 可选独立演示机器人（纯外部 HTTP 客户端，零侵入主服务）
├── server/
│   ├── cmd/
│   │   ├── api/                  # 依赖装配、Gin 服务启动与优雅停机
│   │   └── worker/               # 依赖装配与后台任务调度器
│   ├── migrations/               # golang-migrate 版本化 .up.sql / .down.sql
│   └── internal/
│       ├── config/               # 强类型环境变量/配置加载与校验
│       ├── metrics/              # Prometheus 业务与 HTTP RED 指标定义
│       ├── model/                # 数据模型、状态派生、出价规则与统一业务错误码
│       ├── store/                # MySQL (GORM 事务/行锁)、Redis (缓存/热榜/Session/限流/PubSub) 与 SeaweedFS (S3)
│       ├── service/              # 核心业务逻辑（Auth / Auction / Bid / Settle / Wallet / Media），API 与 Worker 共享
│       ├── sse/                  # 场次 Hub、有界订阅队列、singleflight 补洞与断线重放
│       ├── handler/              # Gin 路由、HTTP/SSE 接口与中间件（Auth/Origin/RateLimit/Metrics）
│       └── worker/               # 到期结算扫描、Outbox 补发器、孤儿媒体 GC
└── web/
    ├── package.json              # pnpm 锁文件与依赖
    └── src/
        ├── app/                  # React Router Data Mode 路由、布局与全局 Provider
        ├── shared/
        │   ├── api/              # 统一 HTTP 客户端（Cookie、错误码、幂等 request_id）与 SSE 客户端
        │   ├── lib/              # 金额分↔元格式化、UTC↔本地时间、服务端时钟偏移校准
        │   └── ui/               # 基于 Kumo UI 封装的业务通用组件
        └── features/
            ├── auth/             # 注册、登录、登出与会话状态
            ├── auctions/         # 拍品大厅、发布拍品、详情页、出价面板与 Kumo Chart 阶梯曲线
            ├── wallet/           # 余额、冻结明细、资金流水、成交单与测试充值
            └── profile/          # 头像上传与个人资料
```

## 核心数据模型

所有金额均以整数最小单位（分，`BIGINT`）存储，所有时间均为 UTC（`DATETIME(6)`），对外 ID 若为 64 位整数则统一序列化为字符串（或使用公开字符串 ID），避免前端 JS 精度丢失。

| 表名 | 核心字段与关键约束 |
| --- | --- |
| `users` | `id`, `public_id` (UNIQUE), `username` (UNIQUE), `nickname`, `password_hash`, `avatar_media_id`, `created_at` |
| `wallets` | `user_id` (PK), `available_balance` (`CHECK >= 0`), `frozen_balance` (`CHECK >= 0`), `updated_at` |
| `wallet_holds` | `id`, `auction_id`, `user_id`, `amount`, `status` (`ACTIVE`/`RELEASED`/`CAPTURED`), `updated_at`；唯一活跃约束确保同一场次仅有一条有效冻结 |
| `wallet_ledger` | `id`, `user_id`, `entry_type` (`TOPUP`/`FREEZE`/`UNFREEZE`/`CAPTURE`/`CREDIT`), `amount`, `available_after`, `frozen_after`, `ref_type`, `ref_id`, `created_at` |
| `auctions` | `id`, `seller_id`, `title`, `description`, `cover_media_id`, `start_price`, `min_increment`, `current_price`, `leader_id`, `bid_count`, `version`（等于最新事件 `seq`）, `status` (`OPEN`/`SOLD`/`UNSOLD`), `starts_at`, `end_at`, `max_end_at`（可选防狙击上限）, `created_at` |
| `bids` | `id`, `auction_id`, `bid_seq`（场次内连续递增）, `bidder_id`, `bidder_nickname_snapshot`, `bidder_public_id`, `amount`, `request_id`, `created_at`；`UNIQUE(auction_id, bidder_id, request_id)` 与 `UNIQUE(auction_id, bid_seq)` |
| `orders` | `id`, `auction_id` (UNIQUE), `buyer_id`, `seller_id`, `final_price`, `winning_bid_id`, `created_at` |
| `auction_events` | `id`, `auction_id`, `seq`, `event_type` (`BID_PLACED`/`AUCTION_SOLD`/`AUCTION_UNSOLD`), `payload` (JSON), `published_at`, `lease_until`, `created_at`；`UNIQUE(auction_id, seq)`，兼作 **Outbox** 与 **SSE 重放日志** |
| `media_objects` | `id`, `object_key` (UNIQUE), `owner_user_id`, `purpose` (`AUCTION_IMAGE`/`AVATAR`), `content_type`, `size_bytes`, `status` (`PENDING`/`ATTACHED`), `created_at` |

持久化场次状态仅为 `OPEN`、`SOLD`、`UNSOLD`；前端展示状态（`UPCOMING` 未开拍 / `LIVE` 竞拍中 / `SETTLING` 待结算 / `SOLD` 已成交 / `UNSOLD` 已流拍）由服务端当前 UTC 时间、`starts_at`、`end_at` 与 `status` 派生。**定时开拍通过时间派生零延迟放行**（出价事务校验 `starts_at <= now < end_at`，无需 Worker 扫表改开拍状态），**到期结拍由 Worker 事务结算**（涉及资金核销与生成成交单）。支持**防狙击延时（Soft-Close）**：临近结拍（如最后 30 秒）产生新出价时自动顺延 `end_at`（不超过 `max_end_at`）并随事件流同步给所有在线客户端。

## 鉴权、安全与故障降级

1. **登录与注册**：`POST /api/auth/register` 创建用户并初始化钱包（赠送演示虚拟余额，支持可配置的开发/测试充值接口）；`POST /api/auth/login` 验证密码哈希，生成高熵随机会话令牌，将其 SHA-256 摘要作为 Redis 键 `bidflow:session:<digest>`，值为 `user_id`，写入时附带固定 TTL（默认 24 小时，可配置）。
2. **Cookie 与 CSRF 防护**：原始令牌通过 `HttpOnly`、`SameSite=Lax`（生产 HTTPS 开启 `Secure`）的同域 Cookie 下发，有效期与 Redis TTL 对齐。所有写请求中间件校验同源 `Origin`（含 `Referer` / `Sec-Fetch-Site` 兜底）。
3. **跨实例登出**：`POST /api/auth/logout` 删除 Redis 键并清除 Cookie，从任意 API 实例立即生效；会话缺失或过期时受保护接口返回 `401`。
4. **分级降级策略**：
   - **Redis 会话故障**：登录、登出及受保护写/隐私接口返回 `503 Service Unavailable`；大厅、公开拍品详情与公开 SSE 流自动降级为访客态，保证核心浏览可用。
   - **Redis 限流单点故障**：会话可验证但限流调用失败时，出价接口自动降级为有界的进程内令牌桶保护，防止突发流量打穿 MySQL。

## 并发事务与资金一致性

### 全局加锁不变式
任何数据库事务**最多锁定 1 条 `auctions` 行**，且必须遵循 **先锁 `auctions`，再按 `user_id ASC` 升序锁 `wallets`** 的统一顺序，从根源消除跨场次并发出价与结拍之间的死锁。

### 出价事务流程（`BidService.PlaceBid`）
限流与参数格式校验全部在事务外完成。进入显式 MySQL 事务后按「先轻量校验、再锁资金」执行：
1. `FOR UPDATE` 锁定目标 `auctions` 行。
2. 按 `(auction_id, bidder_id, request_id)` 查询 `bids`：命中且金额一致直接返回原结果（幂等）；命中但金额不同返回 `409 Conflict`。
3. 读取数据库 `UTC_TIMESTAMP(6)`，校验：`status == OPEN`、`starts_at <= now < end_at`、`bidder_id != seller_id`、金额满足起拍价或 `current_price + min_increment`。无效请求在此直接回滚，不争抢钱包锁。
4. 收集涉及用户（新出价者 + 当前领先者，去重），按 `user_id ASC` 顺序 `FOR UPDATE` 锁定 `wallets`。
5. 资金处理：
   - **换人领先**：校验新出价者可用余额充足，冻结其全额并插入/更新 `wallet_holds`；解冻原领先者冻结款；双方写入 `wallet_ledger`。
   - **同一领先者加价**：仅按差额 `new_amount - old_amount` 追加冻结，更新原冻结记录并写流水。
6. 更新 `auctions`（`current_price`、`leader_id`、`bid_count + 1`、`version + 1`；若启用防狙击且临近结拍，在不超过 `max_end_at` 前提下顺延 `end_at`）。
7. 插入 `bids`（携带昵称快照与 `bid_seq`）及一条 `auction_events`（`seq = auction.version`, `event_type = BID_PLACED`），提交事务。

### 到期自动结算（`SettleService.SettleDueAuctions`）
Worker 周期扫描 `status = OPEN AND end_at <= UTC_TIMESTAMP(6)` 的场次，逐场开启事务：
1. 锁定 `auctions` 行，确认 `status == OPEN` 且数据库时间 `>= end_at`（重复调度直接幂等返回）。
2. 若存在领先者：按 `user_id ASC` 锁定买家与卖家钱包，核销买家 `wallet_holds` 冻结款、增加卖家 `available_balance`，写双方 `wallet_ledger`，插入唯一 `orders` 记录，置场次为 `SOLD` 并写 `AUCTION_SOLD` 事件。
3. 若无人出价：置场次为 `UNSOLD` 并写 `AUCTION_UNSOLD` 事件。

任意时刻均满足资金对账不变式：`wallets.frozen_balance == SUM(该用户 ACTIVE wallet_holds.amount)`。

## 统一事件流与多实例 SSE 链路

1. **统一序号协议**：每个场次维护单调连续的 `seq`（与 `auctions.version` 一致）。无论是出价还是结拍/流拍，SSE 帧均显式输出 `id: <seq>`、`event: <type>`、`data: <json>`，彻底消除出价序号与状态版本号分离导致的漏状态问题。
2. **Fast-Path + Outbox 兜底**：
   - API/Worker 在 `tx.Commit()` 成功后立刻异步将事件发布至 Redis Pub/Sub，实现跨实例毫秒级触达；
   - Worker 低频扫描 `published_at IS NULL` 且超过宽限期的 `auction_events`（通过 `lease_until` 抢占租约），补发至 Redis 并回填 `published_at`，确保进程异常退出时事件零丢失。
3. **本机 Hub 与慢消费者保护**：
   - 各 API 实例按 `auction_id` 维护 Hub 与本机订阅者有界队列（例如容量 64）；队列满时主动断开慢连接，由客户端重连重同步，防止单连接拖垮内存。
   - Hub 记录本机已知 `lastSeq`：收到重复事件（`seq <= lastSeq`）直接忽略；检测到跳号（`seq > lastSeq + 1`）时，用 `singleflight` 按场次合并回查 MySQL 补齐缺失区间。
   - Redis 断线重连后，向本机活跃连接广播 `resync` 信号。
4. **首屏一致性、热点读缓存与断线续传**：
   - 公开拍品详情首屏采用 **Redis Cache-Aside 读缓存**：缓存命中直接返回；未命中时经 `singleflight` 合并回源 MySQL（防热点缓存失效瞬间击穿数据库），不存在的 `auction_id` 缓存短 TTL 空值（防缓存穿透）。出价与结拍事务提交后立即失效对应场次缓存；**所有写事务与资金校验严格以 MySQL 行锁为准**，绝不依赖缓存做交易决策。
   - 回源详情首屏在单一只读事务快照内返回场次状态、服务端当前 UTC 时间、水位 `version` 及最近 50 笔出价；价格曲线接口以该水位作为 `through` 查询，避免首屏与曲线口径不一致。
   - **实时竞拍热榜（ZSET）**：`GET /api/auctions/hot` 读取 Redis `ZSET`（`bidflow:rank:hot_auctions`，score 为 `bid_count`）。出价事务提交后采用 Redis 6.2+ **`ZADD GT`** 单调更新分数（避免并发乱序回写旧值或 `ZINCRBY` 漂移），结拍后由 Worker `ZREM` 移出在拍热榜；缓存冷启动或 Redis 异常时经 `singleflight` 回源 MySQL 降级并预热。
   - SSE 连接建立严格执行「先登记到场次 Hub → 再按 `after` / `Last-Event-ID` 从 MySQL `auction_events` 补发 → 切换实时流」；超出补发上限时直接下发 `resync` 提示前端重读首屏。
   - 服务端定期发送心跳注释保活；Nginx 针对 SSE 路径关闭 `proxy_buffering`。

## 媒体上传与清理

1. 登录后以 `multipart/form-data` 上传至 Go API；中间件限制请求体大小，服务端通过文件内容嗅探（Magic Bytes）校验真实图片格式，生成不可变对象 key（如 `media/<yyyy>/<mm>/<ulid>.<ext>`）写入 SeaweedFS，并在 `media_objects` 写入 `PENDING` 记录。
2. 发布拍品或更新头像时，在数据库事务内校验 `owner_user_id` 归属并将 `media_objects.status` 置为 `ATTACHED`。
3. 页面通过同源 `/media/<object_key>` 加载图片，由 Nginx 反代 SeaweedFS 只读桶并返回长效 `Cache-Control: immutable`。
4. Worker 定时清理超过 24 小时仍处于 `PENDING` 状态的孤儿对象（先删 S3 对象，再删数据库记录）。

## 前端设计与实时交互

- **样式与组件**：使用 Tailwind CSS v4（扫描 `@cloudflare/kumo` 分发文件）与 Kumo UI 语义颜色构建表单、按钮、弹窗、状态徽章与钱包列表；React 根节点建立独立堆叠上下文确保弹层层级正确。用户头像为可选项，未上传自定义头像时基于 `public_id` 确定性生成 Polymarket 风格的多色径向渐变头像。
- **实时状态管理**：详情页使用原生 `EventSource`，按 `seq` 严格去重与顺序应用出价和状态变更；基于首屏返回的 `server_now` 计算时钟偏移校准倒计时；出价按钮自带客户端生成的 `request_id`，弱网重试不重复扣款。
- **价格曲线**：使用 Kumo 内置 `Chart`（`@cloudflare/kumo/components/chart` + `echarts/core` 按需引入，`step: "end"`）绘制阶梯价格曲线，自动复用 Kumo 主题与 `ChartPalette`，悬停提示展示出价人公开昵称、UTC 转本地时间与格式化价格。

## 可观测性适配

项目自身完成应用层可观测性埋点（不在业务 Compose 中捆绑 Prometheus / Grafana 容器），可直接对接外部监控与日志平台：

1. **结构化日志**：统一使用 `log/slog` 输出 JSON 至 `stdout`，全链路透传/生成 `X-Request-ID`，覆盖请求访问日志、Redis 降级 `WARN` 日志与未预期错误 `ERROR` 日志。
2. **Prometheus `/metrics`**：API 暴露 `/metrics`、Worker 暴露独立内部 `/metrics` 端口。HTTP RED 指标严格使用 Gin 路由模板 `c.FullPath()` 防止 URL 参数高基数爆炸；埋入核心业务指标——出价结果与事务耗时、Redis 缓存（`auction_detail` / `hot_rank`）命中率、限流正常与进程内降级分布、单实例活跃 SSE 连接数与慢消费者踢除数、Worker 结拍/Outbox 补发/媒体 GC 计数。
3. **双探针分离**：`GET /healthz`（Liveness）仅反映进程存活，避免外部依赖抖动引发误杀重启；`GET /readyz`（Readiness）校验 MySQL 连通性用于流量摘除。
4. **范围克制**：系统仅包含 `API` 与 `Worker` 进程、无跨服务多跳 RPC，不强行引入重型 OpenTelemetry 分布式追踪，通过 `X-Request-ID` 即可完整定位单次请求。

## 验证与可量化验收指标

1. **k6 压测与资金守恒对账**：在 `scripts/loadtest/` 提供 k6 压测脚本：
   - **热点读压测**：高并发请求 `GET /api/auctions/:id` 与 `/api/auctions/hot`，实测 Redis Cache-Aside + `singleflight` + ZSET 热榜的 QPS、P99 与缓存命中率；
   - **并发抢拍压测**：多虚拟买家并发经 Nginx 打到双 API 实例高频抢拍同一场次并穿插重复 `request_id`，压测后自动核对 MySQL 0 死锁、0 负余额、幂等一致、`wallets.frozen_balance == SUM(ACTIVE holds)` 100% 守恒。
2. **多实例一致性演练与在线演示机器人（可选独立模块）**：`tools/demobot/` 作为完全独立于主服务的外部 HTTP 客户端（Compose `profiles: ["demo"]` 或 K8s 独立 Deployment 按需启停，零侵入主项目），维护多个带独立 CookieJar 的虚拟卖家/买家账号，通过真实 REST API 周期自动补发拍品（含定时开拍与快节奏在拍）并随机加价，保证公开演示站（如 `demo.tar.codes`）24 小时持续呈现鲜活的实时竞拍、热榜变化与阶梯价格曲线。浏览器双标签分别连接 API A（`:18081`）/ API B（`:18082`）端口，可直观验证双端实时同步。
3. **故障恢复测试**：模拟 SSE 断网重连（`Last-Event-ID` 补发）、Redis 重启（重同步信号 + 限流进程内降级 + 公开页访客降级）、Worker 重启（租约过期后 Outbox 补发与幂等结算）。
