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

## 构建

```bash
# 本机（Windows/Linux）
go build -o monitor .

# 或使用 go-build 容器（Linux）
docker exec -u 1000:1000 go-build sh -c 'cd /src && CGO_ENABLED=0 go build -o /out/monitor.new .'
```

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
