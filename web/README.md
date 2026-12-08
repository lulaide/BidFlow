# BidFlow Web

BidFlow 的前端单页应用（SPA），基于 Vite + React 19 + TypeScript 构建，面向 Go 后端同域代理运行。

## 技术栈

- **框架与路由**：React 19、TypeScript（严格模式）、React Router v7（Data Mode：`createBrowserRouter` + `RouterProvider`）
- **样式与组件**：Tailwind CSS v4、`@cloudflare/kumo`（Kumo UI）
- **图表**：Kumo 内置 `Chart`（`@cloudflare/kumo/components/chart`）+ `echarts/core` 按需引入
- **包管理与格式化**：pnpm、Prettier + `prettier-plugin-tailwindcss`

## 常用命令

在 `web/` 目录下执行：

```bash
pnpm install        # 安装依赖
pnpm dev            # 启动本地开发服务（默认 http://localhost:5173）
pnpm typecheck      # TypeScript 类型检查
pnpm build          # 类型检查 + 生产构建（产物输出到 dist/）
pnpm format         # 使用 Prettier 自动格式化并排序 Tailwind 类名
pnpm format:check   # 检查代码格式
```

本地开发时，Vite（[vite.config.ts](./vite.config.ts)）已自动将 `/api`、`/media`、`/healthz` 代理到 `http://localhost:8080`（Nginx 统一入口），保证前后端同源、Cookie 与 SSE 行为与生产一致。

## 目录结构与分层约定

采用 **按业务切片（Feature-Sliced）** 组织代码：

```text
src/
├── main.tsx                # 应用挂载入口
├── styles/
│   └── index.css           # Tailwind v4 + Kumo 样式引入与 #root 独立堆叠上下文
├── app/
│   ├── router.tsx          # React Router Data Mode 路由表
│   └── layout.tsx          # 全局页面骨架（导航栏 + 内容容器）
├── shared/                 # 跨业务复用的底层底座（禁止反向引用 features/）
│   ├── api/                # 统一 fetch 客户端、ApiError、跨模块共享的 DTO 类型
│   ├── lib/                # 纯工具函数（金额分↔元格式化、时间转换、时钟校准）
│   └── ui/                 # 通用展示组件（如基于 public_id 生成的渐变头像）
└── features/               # 按业务领域聚合的独立模块
    ├── auth/               # 注册、登录、登出与登录态
    ├── auctions/           # 拍品大厅、热榜、发布拍品、详情页、SSE 与阶梯曲线
    ├── wallet/             # 余额、冻结明细、资金流水、成交单与测试充值
    └── profile/            # 头像上传与个人资料修改
```

### 两条约定
1. **`index.ts` 作为模块公共出口**：外部模块统一从根目录导入（如 `import { login } from '@/features/auth'`、`import { apiPost } from '@/shared/api'`），避免耦合内部文件路径；模块内部互相引用则直接用相对路径（如 `./api`）。
2. **类型归属原则**：
   - 跨模块复用的响应实体（如 `UserProfile`、`MediaUploadResult`）放在 `src/shared/api/types.ts`；
   - 只服务于单个接口的请求入参（如 `LoginInput`、`UpdateProfileInput`）和私有解包类型，就近写在对应 `features/*/api.ts` 中。

## 请求层与鉴权规范

- 所有请求经由 [src/shared/api/client.ts](./src/shared/api/client.ts) 发出，统一开启 `credentials: 'same-origin'`，浏览器自动携带后端签发的 `HttpOnly; SameSite=Lax` 会话 Cookie。
- 上传文件传 `FormData` 时，不手动设置 `Content-Type`，由浏览器自动生成带 `boundary` 的 `multipart/form-data`。
- 后端非 2xx 响应统一解析为 `ApiError`（包含 `status`、`code`、`message`），并提供 `err.isUnauthorized`（`401`）与 `err.isServiceUnavailable`（`503`）便捷属性。

## Kumo UI 与样式规范速查

- 使用 Kumo 语义颜色 Token（如 `bg-kumo-canvas`、`bg-kumo-base`、`text-kumo-default`、`text-kumo-subtle`、`border-kumo-line`、`ring-kumo-line`），避免手写硬编码色值。
- 正文与交互文字默认 `14px`；标题用 `font-semibold`（不用 `font-bold`，不用 `tracking-*`）。
- hover 颜色切换保持即时响应，不加 `transition-colors`。
- 带阴影的卡片用 `ring ring-kumo-line` 代替 `border` + `shadow`；吸顶导航栏用 `border-b border-kumo-line` 与内容区隔。
- 弹窗（`Dialog.Root`）始终渲染并通过 `open` 属性控制显隐，不使用 `{open && <Dialog.Root />}` 条件渲染。
