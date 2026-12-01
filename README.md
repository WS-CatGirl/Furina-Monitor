# Furina Monitor

Furina Homelab 的监控仪表盘（Go 后端 + 原生前端）。

## 结构

```
.
├── *.go                # Go 后端（main / history / auth / alert / mysql / probe / storage）
├── go.mod / go.sum
├── helper/             # homelab-agent：宿主机只读命令桥（systemd / ss / smbstatus）
├── web/                # 前端（index.html / style.css / app.js / avatars / vendor/echarts）
├── deploy/             # systemd unit（dashboard + agent）
├── Dockerfile          # 旧容器方案（当前用 systemd，保留备用）
├── docker-compose.yml  # 同上
├── .env.example        # 环境变量示例
└── README.md
```

## 环境变量

| 变量 | 必填 | 说明 |
|---|---|---|
| `DASHBOARD_ADMIN_PASSWORD` | ✅ | 仪表盘登录密码（首次写入 users 表） |
| `MYSQL_DSN` | 二选一 | 完整 MySQL DSN（优先） |
| `MYSQL_USER` / `MYSQL_PASSWORD` / `MYSQL_HOST` / `MYSQL_DB` | 二选一 | 分项拼装 DSN |
| `DASHBOARD_WEB_DIR` | 否 | 前端目录（默认 `/app/web`） |
| `DASHBOARD_ASSETS_DIR` | 否 | 背景素材目录（默认 `/assets`） |

复制 `.env.example` 为 `.env` 并填写。

### 站点配置化（模板化，全部可选）

| 变量 | 说明 |
|---|---|
| `DASHBOARD_TITLE` | 浏览器标题 / 站点名，默认 `Furina Homelab` |
| `DASHBOARD_BRAND` / `DASHBOARD_BRAND_SUB` | 侧栏品牌两行，默认 `Furina` / `Homelab` |
| `DASHBOARD_AVATAR` | 头像 URL（`/assets/xxx.png` 或 `https://...`）；留空 = 从素材目录随机图片 |
| `DASHBOARD_MODULES` | 页面开关，逗号分隔；留空 = 全部启用 |
| `DASHBOARD_BG_VIDEO` | `0` = 禁用视频背景（云电脑/低带宽），默认启用 |

示例：只保留「总览 + Docker + 探测」三页，品牌改为自己的：

```bash
DASHBOARD_TITLE=My NAS
DASHBOARD_BRAND=My
DASHBOARD_BRAND_SUB=NAS
DASHBOARD_MODULES=overview,docker,probes
```

## 构建

```bash
# 本机（Windows/Linux）
go build -o monitor .

# 或使用 go-build 容器（Linux）
docker exec -u 1000:1000 go-build sh -c 'cd /src && CGO_ENABLED=0 go build -o /out/monitor.new .'
```

## 跨平台编译

本项目**纯 Go、无 cgo 依赖**，任一平台装了 Go 都能交叉编译到其他平台。

```bash
# Linux / macOS
./build.sh          # 只编本机
./build.sh all      # 编全部目标平台（windows/linux/darwin × amd64/arm64）

# Windows PowerShell
.\build.ps1         # 只编本机
.\build.ps1 all     # 编全部目标平台

# 手动交叉编译
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o monitor .
```

编译产物在 `dist/<os>-<arch>/`，单文件约 6–7 MB（`-s -w` 已去符号表）。

### 平台支持说明

| 平台 | 编译 | 运行 |
|---|---|---|
| Linux amd64 / arm64 | ✅ | ✅ 完整功能 |
| Windows amd64 | ✅ | ⚠️ 可启动，系统类/运维类功能不可用 |
| macOS amd64 / arm64 | ✅ | ⚠️ 同上 |

**为什么 Windows/macOS 只能"能跑但不完整"**：面板大量采集 Linux 特性——`/proc`、systemd（`systemctl`）、ufw、Samba、Tailscale、Docker socket、`/home/samba/shared` 存储扫描。这些在非 Linux 上会返回空/错误，但 Web 服务、登录、基础 CPU/内存/磁盘指标仍可显示（gopsutil 本身跨平台）。

### helper（homelab-agent）

`helper/` 是独立小模块，同样可交叉编译（`cd helper && go build`），但它的实际用途是 Linux 宿主机上的只读命令桥，非 Linux 环境不建议运行。

## 运行

```bash
# 直接运行（开发）
DASHBOARD_ADMIN_PASSWORD=xxx MYSQL_PASSWORD=yyy ./monitor

# systemd（生产）
sudo cp deploy/homelab-dashboard.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now homelab-dashboard
```

监听 `:9000`。依赖：
- MySQL（`homelab` 库，表 `samples` / `probe_samples` / `users` 自动创建）
- `homelab-agent`（helper，unix socket `/run/homelab-agent/agent.sock`）

## 恢复流程（服务器重装后）

1. 装 Debian 13 + Docker
2. `git clone` 本仓库到 `/home/furina/monitor`
3. `cp .env.example .env` 并填写密码
4. 编译 `go build -o monitor .`
5. 部署 `deploy/` 下的 systemd unit（dashboard + agent）并 `enable --now`
6. 起 MySQL 容器后，dashboard 会自动重连（指数退避重连已内置）

## 安全

- `.env`、二进制、备份目录均已在 `.gitignore` 中
- MySQL 密码不再硬编码在源码里，只从环境变量读取
- 前端仅依赖本地 `vendor/echarts.min.js`，无外部 CDN
