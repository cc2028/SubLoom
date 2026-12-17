# SubLoom

<p align="center">
  <strong>轻量、自托管、前后端分离的多源订阅聚合与多端口 SOCKS/Mixed 出口配置管理后台</strong>
</p>

<p align="center">
  <img alt="Go 1.23+" src="https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go&logoColor=white" />
  <img alt="React 19" src="https://img.shields.io/badge/React-19-61DAFB?logo=react&logoColor=black" />
  <img alt="SQLite Pure Go" src="https://img.shields.io/badge/SQLite-Pure_Go-003B57?logo=sqlite&logoColor=white" />
  <img alt="Docker Multi-Arch" src="https://img.shields.io/badge/Docker-amd64%20%7C%20arm64-2496ED?logo=docker&logoColor=white" />
  <img alt="License GPL-3.0" src="https://img.shields.io/badge/License-GPL--3.0-blue.svg" />
</p>

SubLoom 面向个人与小团队自托管场景，将零散的手动节点与多份上游订阅统一归一化管理、自动按地区打标、在线真代理测速，并通过灵活的分组规则与多端口入站编排，实时编译输出 **Mihomo (Clash Meta) YAML** 与 **Sing-box JSON** 订阅配置。

---

## 核心特性

- **多源聚合与自动打标**：支持手动节点（表单 / 分享链接 / Clash YAML / Sing-box JSON）与多上游订阅（Base64 / Clash / Sing-box）定时或手动同步，自动识别地区标签（Emoji / 中英文 / 机场代码 → ISO 地区码），并支持手动覆盖。
- **双模式并发测速**：支持显式切换 **真实延迟**（临时拉起 `mihomo` 内核执行真代理 HTTP 204 / 可选下行吞吐测速）与 **TCP 延迟**（纯 Go TCPing），前端通过 `fetch` 流式读取 SSE 实时刷新结果；支持在后台「配置」页一键下载或修复适配当前 OS/Arch 的 `mihomo` 内核。
- **混合规则分组引擎**：支持按地区、订阅源、协议与正则动态匹配节点，同时支持手动钉选/排除与分组嵌套（内置有向环检测），可一键生成常用地区分组并自由拖拽排序。
- **多端口入站与双内核下发**：像多出口网关一样为每个用户配置多个本地 `SOCKS5 / HTTP / Mixed` 入站监听端口（支持按地区批量生成、自定义鉴权与监听地址），通过免登录短标识链接 `/sub/<shortId>` 按客户端 User-Agent 自动或指定输出 **Mihomo YAML** / **Sing-box JSON**。
- **全量备份与运行审计**：支持事务级 JSON 全量备份导出与导入还原（自动保留管理员密钥状态），内置系统操作日志与按天轮转文件日志。
- **零依赖单镜像多架构部署**：纯 Go 零 CGO SQLite 编译 + `caddy:2-alpine` 单容器托管前后端，原生交叉编译 `linux/amd64` 与 `linux/arm64`，数据统一挂载 `/data`。

---

## 技术栈

| 层级 | 技术选型 | 说明 |
| :--- | :--- | :--- |
| **后端框架** | Go 1.23, Gin, GORM | 轻量 REST API (`/api/*`) + 订阅下发 (`/sub/:shortId`) + SSE 流式推送 |
| **数据存储** | SQLite (`github.com/glebarez/sqlite`) | 纯 Go 零 CGO 实现，无跨平台静态编译障碍 |
| **认证与日志** | JWT (`golang-jwt/jwt/v5`), `log/slog` | Bearer Token 鉴权、`/sub` IP 限流、按天轮转文件日志 |
| **测速内核** | Mihomo (Clash Meta) / Go TCPing | 按需临时进程真代理测速 + 纯 Go TCPing 双模式 |
| **前端框架** | React 19, TypeScript, Vite 6 | SPA 独立构建，支持同源或跨域直连后端 |
| **UI 与状态** | Tailwind CSS, Radix UI (shadcn/ui), TanStack Query & Table, Zod, Lucide Icons | Slate 中性色板，支持 Light / Dark / System 主题切换 |
| **容器与 CI** | Caddy 2 (`caddy:2-alpine`), Docker Buildx, GitHub Actions, GHCR | 单镜像反代 `/api` 与 `/sub` 并托管前端静态资源，自动构建多架构镜像 |

---

## 核心架构与工作原理

### 1. 数据流与编译管线

```text
手动节点 / 上游订阅 (URI / Base64 / Clash YAML / Sing-box JSON)
        │
        ▼  [Parser + Region Engine]
统一中间表示 (Canonical Node IR) + 地区自动识别 + 稳定指纹同步
        │
        ▼  [Prober Engine]
真实延迟 (临时 Mihomo 核心) / TCP 延迟 (Go TCPing) ──► SSE 实时流式推送
        │
        ▼  [Group Engine]
动态规则匹配 (地区 / 订阅 / 协议 / 正则) + 手动覆写 + 嵌套循环检测
        │
        ▼  [Dual-Core Compiler]
前缀拼接 → 可选端点去重 → 重名消歧 → 可选树摇 → 空组兜底
        │
        ├──► Mihomo YAML  (/sub/:shortId?target=mihomo)
        └──► Sing-box JSON (/sub/:shortId?target=singbox)
```

### 2. 关键设计逻辑

- **统一中间表示（Canonical Node IR）**：所有外部来源节点在入库前均归一为标准 `CanonicalNodeConfig` 结构，编译器仅消费 IR，不将原始外部配置直透到目标内核，保证跨内核输出的一致性与可控性。
- **稳定指纹同步（Stable Fingerprint）**：上游订阅同步时，基于 `hash(subscription_id + protocol + server + port + key_credential)` 匹配已有节点，增量更新节点参数并保留数据库 ID、手动地区覆盖（`region_override`）、启停状态与手动分组关系，避免“全删重建”破坏已有配置。
- **双内核编译安全保证**：
  - 导出前依次执行「前缀拼接 → 可选端点去重（手动节点优先）→ 重名消歧（追加 ` #2` 等）→ 可选树摇」。
  - 绝不输出空 `proxies` / `outbounds` 的分组（无匹配节点时自动降级兜底 `DIRECT` / `direct` 并返回 Warning）。
  - Sing-box 编译遇到 `fallback` / `load-balance` 策略时自动降级为 `urltest` 并在 Warnings 中标注；拒绝规则使用 Sing-box 1.11+/1.12+ 路由动作 `action: "reject"`。
- **按需临时进程测速**：
  - 真实延迟模式仅在测速任务执行期间拉起单个临时 `mihomo` 进程配合 Go 协程并发检测，测完、超时或取消后立即强杀进程并清理临时目录，不常驻占用端口。
  - 真实延迟与 TCP 模式由用户显式切换，缺失 `mihomo` 内核时不静默降级，直接提示并引导在「配置」页一键下载（内置 GitHub API 限流自动回退解析）。
- **前后端彻底分离与安全边界**：
  - 后端不内嵌任何前端页面，仅提供 JSON API 与订阅端点；前端支持通过 `VITE_API_BASE_URL` 独立跨域部署或设为 `/` 由反向代理同源托管。
  - 管理员密码优先级为 `进程环境变量 ADMIN_PASSWORD > data/.env 中的 ADMIN_PASSWORD > 首次启动自动生成 8 位随机密码并写入 data/.env`；`JWT_SECRET` 未配置时自动生成并持久化至 SQLite。

---

## 快速部署（Docker 推荐）

基于 `caddy:2-alpine` 打包的单镜像方案：Caddy 将 `/api/*` 与 `/sub/*` 反向代理至内部 Go 后端（`127.0.0.1:7901`），其余路径托管前端静态文件。所有持久化数据统一挂载至 `/data`（内部自动映射为 `/data/data` 数据库与 `.env`、`/data/logs` 日志、`/data/bin` 运行时下载的 `mihomo` 内核）。

### 方式一：直接拉取公开多架构镜像（Docker Run）

```bash
# 从 GHCR 拉取（也可替换为 Docker Hub 镜像：codecai/subloom:latest）
docker run -d --name subloom \
  -p 8080:80 \
  -v $(pwd)/data:/data \
  -e TZ=Asia/Shanghai \
  --restart unless-stopped \
  ghcr.io/cc2028/subloom:latest
```

> 完整 Docker 参数说明与挂载指南见 [docs/dockerhub.md](docs/dockerhub.md)。首次启动未设置 `ADMIN_PASSWORD` 时，会自动生成 8 位随机管理员密码，可通过 `docker logs subloom` 或查看宿主机 `./data/data/.env` 获取。

### 方式二：使用 Docker Compose

```bash
# 直接拉取 GHCR 公开多架构镜像并启动（如需本地构建，可切换 docker-compose.yml 中的 build 配置）
docker compose up -d
```

> 如需在构建镜像时按目标架构预装 `mihomo` 内核，或在国内网络环境指定 Go 模块代理：
> ```bash
> docker build \
>   --build-arg INCLUDE_MIHOMO=true \
>   --build-arg GOPROXY=https://goproxy.cn,direct \
>   -t subloom:latest .
> ```

### 方式三：自行构建并推送多架构镜像

仓库内置 [.github/workflows/docker.yml](.github/workflows/docker.yml)，推送至 `main` 分支或发布 `v*` 标签时会自动构建 `linux/amd64` + `linux/arm64` 多架构镜像并同时推送至 `ghcr.io` 与 Docker Hub（发布 `v*` 标签时还会自动创建 GitHub Release）。也可在本地使用 Buildx 交叉编译推送：

```bash
docker buildx build \
  --platform linux/amd64,linux/arm64 \
  -t ghcr.io/cc2028/subloom:latest \
  --push .
```

---

## 本地开发与源码运行

本地开发需预先安装 **Go 1.23+**、**Node.js 22+** 与 **pnpm**。根目录脚本默认均使用 `test` 环境：

```bash
# 1. 启动后端（加载 backend/env.test，监听 :7901）
./run_backend.sh start

# 2. 启动前端（加载 frontend/env.test，Vite 热更新监听 :7902）
./run_frontend.sh start
```

访问 `http://127.0.0.1:7902` 即可进入管理后台，初始密码查看后端启动控制台输出或 `backend/bin/data/.env`。

```bash
# 常用构建与测试命令（env 可选 test | prod，默认 test）
./run_backend.sh build [test|prod]    # 零 CGO 编译到 backend/bin/main
./run_backend.sh start prod           # 以 prod 环境启动后端 (:7901)
./run_backend.sh test                 # 运行 Go 全量单元测试与集成测试

./run_frontend.sh build [test|prod]   # TypeScript 检查并打包到 frontend/bin
./run_frontend.sh start prod          # 预览 prod 构建产物 (:7902)
./run_frontend.sh test                # 运行 TypeScript 类型检查
```

---

## 客户端订阅拉取

在后台「用户」页创建订阅配置后，客户端可直接拉取订阅链接（免登录，内置 IP 限流保护）：

```text
# 自动按 User-Agent 识别 Mihomo / Sing-box
https://your-domain.com/sub/<shortId>

# 显式指定目标内核格式
https://your-domain.com/sub/<shortId>?target=mihomo
https://your-domain.com/sub/<shortId>?target=singbox
```

---

## 环境变量速查

| 服务 | 环境 | 配置文件 | 关键默认值 |
| :--- | :--- | :--- | :--- |
| **Backend** | `test` | `backend/env.test` | `PORT=7901`, `GIN_MODE=debug`, `LOG_LEVEL=debug`, `DB_PATH=./data/sub-test.db`, `CORS_ORIGINS=http://127.0.0.1:7902,http://localhost:7902` |
| **Backend** | `prod` | `backend/env.prod` | `PORT=7901`, `GIN_MODE=release`, `LOG_LEVEL=info`, `DB_PATH=./data/sub.db`, `CORS_ORIGINS=*` |
| **Frontend** | `test` | `frontend/env.test` | `VITE_APP_ENV=test`, `VITE_API_BASE_URL=http://127.0.0.1:7901` |
| **Frontend** | `prod` | `frontend/env.prod` | `VITE_APP_ENV=prod`, `VITE_API_BASE_URL=https://api.example.com/`（Docker 同源部署时自动设为 `/`） |

**后端可选环境变量**（优先级：`进程环境变量 > backend/env.<APP_ENV> > 代码默认值`）：
- `ADMIN_PASSWORD`：管理员登录密码（未设时读取 `data/.env`，仍为空则自动生成 8 位随机密码并写入 `data/.env`）。
- `JWT_SECRET`：JWT 签名密钥（未设时自动生成并持久化到 SQLite）。
- `LOG_LEVEL`：日志级别，支持 `debug | info | warn | error`（文件日志 `./logs/main.log` 按天轮转保留 5 天）。
- `MIHOMO_BIN`：手动指定 `mihomo` 二进制绝对路径（未设时自动探测应用 `bin/mihomo` 与系统 `PATH`）。
- `DEFAULT_LISTEN_ADDR`：生成多端口入站时的默认监听地址（默认 `127.0.0.1`）。

---

## 仓库目录结构

```text
.
├── backend/                  # Go 后端工程（Gin + Pure-Go SQLite + 编译/测速/同步引擎）
├── frontend/                 # React 19 + Vite + TypeScript + Tailwind 前端工程
├── docker/                   # Caddyfile 反向代理配置与容器入口守护脚本
├── Dockerfile                # 多阶段零 CGO 跨平台构建 + caddy:2-alpine 运行镜像
├── docker-compose.yml        # 单容器快速部署编排
├── .github/workflows/        # GitHub Actions 自动构建并推送多架构镜像至 GHCR
├── run_backend.sh            # 本地后端构建 / 启动 / 测试脚本
├── run_frontend.sh           # 本地前端构建 / 启动 / 测试脚本
├── AGENTS.md                 # 工程协作与架构规范
└── LICENSE                   # GNU General Public License v3.0
```

---

## 致谢

本项目受益于以下优秀的开源项目：

- [Mihomo (MetaCubeX)](https://github.com/MetaCubeX/mihomo) — 高性能代理核心与测速内核
- [Sing-box (SagerNet)](https://github.com/SagerNet/sing-box) — 通用代理平台与配置生态
- [Caddy](https://github.com/caddyserver/caddy) — 简洁高效的 Web 服务器与反向代理
- [glebarez/sqlite](https://github.com/glebarez/sqlite) — 纯 Go 零 CGO SQLite 驱动
- [shadcn/ui](https://ui.shadcn.com/) & [Radix UI](https://www.radix-ui.com/) — 现代 React 无障碍组件设计体系

---

## 免责声明

1. 本项目仅作为开源的代理配置聚合、分组编排与本地测试管理工具，**不内置、不提供、不推荐任何代理节点、订阅服务或网络接入渠道**。
2. 请使用者严格遵守所在国家或地区的相关法律法规，仅将本项目用于合法的网络调试、技术研究与合规自托管场景。
3. 使用本项目所产生的一切风险与法律责任均由使用者自行承担，项目作者及贡献者不对任何直接或间接损失负责。

---

## 开源协议

本项目基于 **[GNU General Public License v3.0 (GPL-3.0)](LICENSE)** 协议开源。
