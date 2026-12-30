# SubLoom

轻量、自托管的多源订阅聚合与多端口 SOCKS / Mixed 出口配置管理后台，支持统一节点归一化、地区自动打标、Mihomo 真代理 / TCP 双模式并发测速，并实时编译输出 **Mihomo (Clash Meta) YAML** 与 **Sing-box JSON** 订阅配置。

- **GitHub 源码与完整文档**：<https://github.com/cc2028/SubLoom>
- **问题反馈（Issues）**：<https://github.com/cc2028/SubLoom/issues>
- **版本发布（Releases）**：<https://github.com/cc2028/SubLoom/releases>
- **开源协议**：GNU General Public License v3.0 (GPL-3.0)

---

## 镜像说明与支持架构

本镜像基于 `caddy:2-alpine` 单容器封装：内置 Caddy 将 `/api/*` 与 `/sub/*` 反向代理至内部 Go 后端（零 CGO 纯 Go SQLite），其余路径托管 React 前端静态页面。

- **支持架构**：`linux/amd64`、`linux/arm64`
- **镜像地址**：
  - Docker Hub：`codecai/subloom`
  - GitHub Container Registry：`ghcr.io/cc2028/subloom`
- **标签说明**：
  - `latest`：最新稳定版（随 `main` 分支及正式 `v*` 标签更新）
  - `<major>.<minor>.<patch>`（如 `1.0.0`）：指定正式发行版本
  - `<major>.<minor>`（如 `1.0`）：同次版本号最新修订版
  - `main`：主分支最新构建

---

## 快速部署

### 方式一：Docker Run

```bash
docker run -d --name subloom \
  -p 8080:80 \
  -v $(pwd)/data:/data \
  -e TZ=Asia/Shanghai \
  --restart unless-stopped \
  codecai/subloom:latest
```

启动后访问 `http://<服务器IP>:8080` 进入管理后台。

> **初始管理员密码**：未设置 `ADMIN_PASSWORD` 时，首次启动会自动生成 8 位随机密码并写入 `/data/data/.env`，可通过以下命令查看：
> ```bash
> docker logs subloom
> # 或直接查看宿主机挂载文件
> cat ./data/data/.env
> ```

### 方式二：Docker Compose

创建 `docker-compose.yml`：

```yaml
services:
  subloom:
    image: codecai/subloom:latest
    # 也可使用 GHCR 镜像：
    # image: ghcr.io/cc2028/subloom:latest
    container_name: subloom
    restart: unless-stopped
    ports:
      - "8080:80"
    volumes:
      - ./data:/data
    environment:
      TZ: Asia/Shanghai
      LOG_LEVEL: info
      # ADMIN_PASSWORD: "your-password"
      # DEFAULT_LISTEN_ADDR: "127.0.0.1"
```

启动服务：

```bash
docker compose up -d
```

---

## 环境变量参数说明

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `ADMIN_PASSWORD` | *自动生成* | 管理员登录密码。未设置时读取 `/data/data/.env`，仍为空则首次启动自动生成 8 位随机密码并持久化写入。 |
| `JWT_SECRET` | *自动生成* | JWT 登录令牌签名密钥。未设置时自动生成并持久化到 SQLite 数据库。 |
| `TZ` | `Asia/Shanghai` | 容器时区，影响日志时间与定时订阅同步时间。 |
| `LOG_LEVEL` | `info` | 后端日志级别，可选：`debug` / `info` / `warn` / `error`。文件日志按天轮转并保留最近 5 天。 |
| `DEFAULT_LISTEN_ADDR` | `127.0.0.1` | 批量生成多端口入站监听规则时的默认监听地址（如局域网使用可设为 `0.0.0.0`）。 |
| `CADDY_PORT` | `80` | 容器内 Caddy 监听端口（使用 `network_mode: host` 时可修改此端口避免冲突）。 |
| `PORT` | `7901` | 容器内 Go 后端服务监听端口（仅容器内部回环通信，一般无需修改）。 |
| `MIHOMO_BIN` | *自动探测* | 手动指定 `mihomo` 测速内核路径；留空时自动探测 `/data/bin/mihomo` 与系统 `PATH`。 |
| `DB_PATH` | `./data/sub.db` | SQLite 数据库路径（容器内 `/app/data` 已软链至 `/data/data`）。 |
| `CORS_ORIGINS` | `*` | 允许跨域访问的 Origin 列表，多个值用英文逗号分隔。 |

---

## 持久化数据卷说明

容器内所有运行数据统一通过 `/data` 持久化，宿主机只需挂载单个目录（如 `-v $(pwd)/data:/data`）：

| 容器路径 | 用途说明 |
| :--- | :--- |
| `/data/data` | SQLite 数据库文件（`sub.db`）与自动生成的 `.env`（含初始管理员密码） |
| `/data/logs` | 后端运行日志文件（`main.log`，按天轮转保留 5 天） |
| `/data/bin` | 在后台「配置」页一键在线下载的 `mihomo` 测速内核（默认镜像不预装以保持体积精简） |

---

## 健康检查与订阅拉取

- **健康检查**：镜像内置 `HEALTHCHECK`，每 30 秒探测 `http://127.0.0.1:${CADDY_PORT}/api/health`。
- **客户端订阅地址**（在后台「用户」页创建后获得，免登录拉取，内置 IP 限流）：
  - 自动按 User-Agent 识别：`https://<你的域名>/sub/<shortId>`
  - 显式指定 Mihomo：`https://<你的域名>/sub/<shortId>?target=mihomo`
  - 显式指定 Sing-box：`https://<你的域名>/sub/<shortId>?target=singbox`

---

## 前置 Nginx 反向代理参考

容器内 Caddy 已默认信任私网/回环代理网段（`private_ranges`）。如在宿主机使用 Nginx 作为前置反向代理，建议传递以下请求头以确保后台「拉取IP」与限流识别到客户端真实 IP（而非 `172.17.0.1`）：

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    # SSE 测速流式输出建议关闭缓冲
    proxy_buffering off;
    proxy_read_timeout 300s;
}
```

---

## 免责声明

本项目仅作为开源的代理配置聚合、分组编排与本地测试管理工具，不内置、不提供、不推荐任何代理节点或订阅服务。请严格遵守所在国家或地区的相关法律法规。

更多架构细节、源码构建方式与更新日志，请访问 GitHub 仓库：<https://github.com/cc2028/SubLoom>
