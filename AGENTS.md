# AGENTS.md — 工程协作与架构规范

本文档面向 AI 编程助手与项目协作者，定义本仓库的技术约束、架构不变量、开发测试命令与文档同步规则。

---

## 1. 项目概览

SubLoom 是一个轻量、自托管、前后端彻底分离的订阅聚合与多 SOCKS 出口配置管理后台：
- **后端（`backend/`，默认端口 `:7901`）**：Go + Gin + SQLite（纯 Go `github.com/glebarez/sqlite` + GORM），纯 JSON REST API (`/api/*`) + 公开订阅下发 (`/sub/:shortId`) + CORS 跨域支持 + Bearer JWT 鉴权（不再内嵌前端静态文件）。
- **前端（`frontend/`，默认端口 `:7902`）**：React 19 + TypeScript + Vite 6 + Tailwind CSS + shadcn/ui 风格组件（Radix UI + Lucide Icons + TanStack Query + TanStack Table + Zod），通过 `VITE_API_BASE_URL` 直连后端 API。
- **核心能力**：手动节点与上游订阅导入 → 统一节点 IR 与自动地区打标 → Mihomo 单临时核心进程真代理 URL-Test/下载并发测速（支持 `bin/mihomo` 在线下载，前端通过 `fetch` 流式读取 SSE）→ 混合规则节点组 → 短 ID 多 SOCKS 监听配置与 Mihomo YAML / Sing-box JSON 双内核编译下发。

---

## 2. 仓库目录结构

```text
./
├── AGENTS.md                       # 本文件：工程规范与架构红线
├── README.md                       # 项目简介、启动脚本、环境配置与订阅用法
├── .gitignore                      # 仅保留源文件，忽略编译/依赖/运行产物
├── .dockerignore                   # Docker 构建上下文忽略规则
├── .github/workflows/docker.yml    # GitHub Actions 多架构构建并推送至 ghcr.io
├── Dockerfile                      # caddy:2-alpine 单镜像多架构构建（amd64/arm64）
├── docker-compose.yml              # 单容器部署示例（挂载 /data 持久化）
├── docker/
│   ├── Caddyfile                   # Caddy 反向代理 /api、/sub 与静态 SPA 托管
│   └── entrypoint.sh               # 初始化 /data 软链并守护前后端双进程
├── run_backend.sh                  # 后端构建/启动/测试脚本（默认 test 环境）
├── run_frontend.sh                 # 前端构建/启动/测试脚本（默认 test 环境）
├── backend/                        # 独立 Go 后端工程（默认监听 :7901）
│   ├── env.test                    # test 环境配置（debug、sub-test.db、放行 7902 CORS）
│   ├── env.prod                    # prod 环境配置（release、sub.db、CORS=*）
│   ├── go.mod                      # module backend
│   ├── go.sum
│   ├── main.go                     # Go 服务端入口（CORS + /api + /sub + JSON 404）
│   └── internal/
│       ├── config/                 # 环境变量 + env.<APP_ENV> 加载、默认配置与可执行文件同目录 DB_PATH 解析
│       ├── model/                  # GORM 数据模型与 Canonical Node IR
│       ├── repository/             # SQLite 初始化、迁移与数据访问
│       ├── region/                 # 地区自动识别引擎（Emoji/中英文/机场代码 → ISO）
│       ├── parser/                 # URI / Clash YAML / Sing-box JSON 解析与指纹计算
│       ├── group/                  # 节点组动态匹配、手动覆写、嵌套循环检测与地区组自动生成
│       ├── prober/                 # 双模式测速引擎（mihomo 真代理 + TCPing 降级 + SSE Hub）
│       ├── compiler/               # Mihomo YAML & Sing-box JSON 双内核编译器
│       ├── scheduler/              # 上游订阅定时与手动同步引擎
│       ├── middleware/             # CORS 中间件、Bearer/Cookie JWT 鉴权、/sub 限流防爆破
│       └── handler/                # REST API + SSE + /sub/:shortId 下发
└── frontend/                       # 独立 React + Vite 前端工程（根目录仅保留配置文件，默认监听 :7902）
    ├── env.test                    # VITE_API_BASE_URL=http://127.0.0.1:7901
    ├── env.prod                    # VITE_API_BASE_URL=https://api.example.com/
    ├── package.json / tsconfig.json / vite.config.ts / tailwind.config.js / postcss.config.js
    └── src/
        ├── index.html              # Vite 应用入口 HTML（root: src）
        ├── main.tsx / App.tsx / vite-env.d.ts
        ├── api/client.ts           # HTTP / Bearer / fetch SSE / /sub URL 封装
        ├── types/index.ts          # 前后端契约 TypeScript 类型定义
        ├── lib/utils.ts            # 纯工具函数
        ├── styles/globals.css      # Tailwind & 主题 CSS 变量
        ├── components/{layout,ui}/ # 布局壳层与 shadcn/ui 原子组件
        └── pages/                  # auth / dashboard / nodes / groups / users / settings 页面
```

---

## 3. 核心架构不变量（红线）

1. **零 CGO 纯 Go SQLite**：数据库驱动必须保持 `github.com/glebarez/sqlite`，禁止引入需要 CGO 的 `mattn/go-sqlite3`，确保 `CGO_ENABLED=0` 跨平台静态编译无障碍。
2. **前后端彻底分离**：
   - 后端严禁引入 `embed.FS` 或任何前端页面渲染逻辑，仅暴露 `/api/*` 与 `/sub/:shortId`（未匹配路由返回 JSON `404`）。
   - 前端通过 `VITE_API_BASE_URL` 跨域直连后端，使用 `Authorization: Bearer <token>` 鉴权，SSE 测速必须使用 `fetch` 流式读取（禁止依赖跨域 Cookie 或把 JWT 放进 URL Query）。
3. **统一中间表示（Canonical Node IR）**：所有节点来源（表单、分享链接、Clash YAML、Sing-box JSON）必须先归一为 `model.CanonicalNodeConfig` 后落库；编译器只能消费 IR，禁止把原始外部字符串直透到内核配置。
4. **稳定指纹同步（Stable Fingerprint）**：上游订阅同步必须按 `hash(subscription_id + protocol + server + port + key_credential)` 匹配已有节点，保留节点的数据库 ID、`region_override`、`enabled` 及手动组覆写关系，禁止“全删重建”。
5. **双内核编译安全保证**：
   - 导出前必须执行「前缀拼接 → 可选端点去重（手动节点优先）→ 重名消歧（追加 ` #2` 等）→ 可选树摇」。
   - 不允许输出空 `proxies`/`outbounds` 的节点组（无匹配时自动降级兜底 `DIRECT`/`direct` 并附加 Warning）。
   - Sing-box 遇到 `fallback` / `load-balance` 策略时降级为 `urltest` 并在 `Warnings` 中明确标注；拒绝规则使用 Sing-box 1.11+/1.12+ 路由动作 `action: "reject"`。
6. **Mihomo 测速安全保证**：
   - 采用单临时 `mihomo` 核心进程 + Go 协程并发执行，按需启动、测完或超时/取消后立即强杀进程并清理临时目录，禁止常驻泄露进程或端口。
   - 支持用户显式切换 `TCP`（纯 Go TCPing）与 `真实延迟`（`mihomo` 204）测速模式；`真实延迟` 模式下未检测到本地 `mihomo` 或应用 `bin/mihomo` 时禁止静默降级，直接提示失败并引导在「配置」页下载 `mihomo` 至 `bin/mihomo`。
7. **UI 视觉红线**：
   - 遵循 shadcn/ui **Slate 中性色板 + Blue (`blue-600/500`) 主按钮 + Emerald (`emerald-600/500`) 正向语义色**，支持 `Light / Dark / System` 切换。
   - 所有技术数据（IP/域名、端口、`server:port`、短 ID、订阅链接、正则、账密、延迟/带宽数字、YAML/JSON 预览）必须使用 `font-mono tabular-nums`。
8. **文档同步义务**：仅在改动端口、启动脚本、环境变量、部署方式或上述核心架构红线时，同步更新 `README.md` 与 `AGENTS.md`（表结构与 API 细节以源码为准）。

---

## 4. 常用开发、构建与测试命令

### 根目录统一脚本（默认环境均为 `test`）
```bash
# 后端（默认监听 :7901）
./run_backend.sh build [test|prod]   # 编译零 CGO 二进制到 backend/bin/main
./run_backend.sh start [test|prod]   # 加载 backend/env.<env> 并前台启动（SQLite 落盘至 backend/bin/data/）
./run_backend.sh test                # 运行 Go 全量单元测试与集成测试

# 前端（默认监听 :7902）
./run_frontend.sh build [test|prod]  # 类型检查并按指定模式打包到 frontend/bin
./run_frontend.sh start [test|prod]  # test 启 Vite 热更新(:7902)；prod 启 vite preview(:7902)
./run_frontend.sh test               # 运行 TypeScript 类型检查
```

### 运行环境与关键变量

| 服务 | 环境 | 默认文件 | 关键默认值 |
| :--- | :--- | :--- | :--- |
| **Backend** | `test` | `backend/env.test` | `PORT=7901`, `GIN_MODE=debug`, `LOG_LEVEL=debug`, `DB_PATH=./data/sub-test.db`, `CORS_ORIGINS=http://127.0.0.1:7902,http://localhost:7902` |
| **Backend** | `prod` | `backend/env.prod` | `PORT=7901`, `GIN_MODE=release`, `LOG_LEVEL=info`, `DB_PATH=./data/sub.db`, `CORS_ORIGINS=*` |
| **Frontend** | `test` | `frontend/env.test` | `VITE_APP_ENV=test`, `VITE_API_BASE_URL=http://127.0.0.1:7901` |
| **Frontend** | `prod` | `frontend/env.prod` | `VITE_APP_ENV=prod`, `VITE_API_BASE_URL=https://api.example.com/` |

后端配置加载优先级：`进程显式环境变量 > backend/env.<APP_ENV> > 代码内置默认值`；编译产物运行时的相对 `DB_PATH`、`./data/.env` 与 `./logs/main.log` 自动解析至可执行文件所在目录（即 `backend/bin/data/` 与 `backend/bin/logs/`）。管理员密码按 `进程环境变量 ADMIN_PASSWORD > data/.env 中的 ADMIN_PASSWORD > 随机生成 8 位字母数字密码写入 data/.env 并打印到控制台和日志` 确定（无需页面初始化，修改密码请直接调整环境变量或 `data/.env`）。其余可选后端环境变量：`LOG_LEVEL`（支持 `debug|info|warn|error`，`test` 默认 `debug`、`prod` 默认 `info`）、`JWT_SECRET`（不设时自动生成并持久化到 SQLite）、`MIHOMO_BIN`（自动探测）、`DEFAULT_LISTEN_ADDR`（默认 `127.0.0.1`）。日志文件 `./logs/main.log` 按天轮转并保留最近 5 天。

---

## 5. 代码与提交约定

- 后端遵循标准 Go 分层：`handler`（HTTP 编解码与参数校验）→ 领域包（`parser`/`group`/`compiler`/`prober`/`scheduler`）→ `repository`（持久化）。
- 新增或修改核心领域逻辑（解析器、地区识别、组匹配/循环检测、编译器、测速引擎、CORS/鉴权、API）必须配套编写自动化测试。
- 仅向仓库提交源码与配置模板（含 `env.test`/`env.prod`），严禁提交 `.db` 运行数据文件、`backend/bin/`、`frontend/bin/` 与 `frontend/node_modules/`。
- 保留 `backend/bin/data/`（与 `backend/bin/mihomo`）：清理后端编译产物时仅删除 `backend/bin/main`，**禁止整目录删除 `backend/bin/`**，确保仅在用户手动删除数据文件时才清空数据。
- 验证与测试通过后**不要立即提交到本地分支**，需先汇报改动与验证结果，待用户明确确认并要求提交后再执行本地提交。
