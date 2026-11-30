# 从零部署指南（全新 Debian 13）

> 目标：一台**刚装完 Debian 13（标准安装，带 sudo 用户）**的空服务器，从零把 Furina Monitor 跑起来。
> 本指南假设服务器能访问互联网（国内网络可用阿里云镜像加速）。

---

## 0. 前置条件

- Debian 13（标准安装，非 Live）
- 一个带 `sudo` 权限的普通用户（下称 `furina`）
- 能访问外网（至少能访问 GitHub / 阿里云镜像）

---

## 1. 安装基础依赖

```bash
sudo apt update
sudo apt install -y git curl ca-certificates
```

`build-essential` 不需要——本项目纯 Go，无 cgo。

---

## 2. 安装 Go（国内镜像）

官方 `go.dev` 在国内经常超时，用阿里云镜像：

```bash
GO_VER=1.24.13
curl -fsSL "https://mirrors.aliyun.com/golang/go${GO_VER}.linux-amd64.tar.gz" -o /tmp/go.tgz
sudo tar -C /usr/local -xzf /tmp/go.tgz
echo 'export PATH=/usr/local/go/bin:$PATH' >> ~/.bashrc
source ~/.bashrc
go version   # go1.24.13 linux/amd64
```

国内代理（含依赖下载）：

```bash
go env -w GOPROXY=https://goproxy.cn,direct
```

> ARM 服务器把 `amd64` 换成 `arm64`。

---

## 3. 拉取源码

```bash
cd ~
git clone ssh://git@git.ws-catgirl.top:2222/WS-CatGirl/Furina-Monitor.git monitor
# 或 https://github.com/WS-CatGirl/Furina-Monitor.git（需 token）
cd monitor
```

如果服务器上没有 SSH 密钥，先 `ssh-keygen -t ed25519` 并把公钥加到 Gitea/GitHub 账户。

---

## 4. 配置环境变量

```bash
cp .env.example .env
chmod 600 .env
nano .env    # 填写 DASHBOARD_ADMIN_PASSWORD、MYSQL_*（可选）
```

最小可用配置（只要登录能用）：

```ini
DASHBOARD_ADMIN_PASSWORD=改成你的密码
```

如果要启用历史/探测（需要 MySQL）：

```ini
MYSQL_USER=homelab
MYSQL_PASSWORD=你的MySQL密码
MYSQL_HOST=127.0.0.1:3306
MYSQL_DB=homelab
```

> 不配 MySQL 时，仪表盘仍可运行（实时指标、页面、登录），只是历史曲线/探测数据为空。

---

## 5. 编译

```bash
# 本机平台
./build.sh

# 或手动
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o monitor .
```

产物：`dist/local/monitor`（约 6.6 MB）。

---

## 6. 安装 systemd 服务

```bash
sudo cp deploy/homelab-dashboard.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now homelab-dashboard
```

> 注意：unit 里 `ExecStart=/home/furina/monitor/monitor`、`WorkingDirectory=/home/furina/monitor`，如果你把仓库放在别的位置，需要同步修改 unit。

（可选）homelab-agent 命令桥：

```bash
sudo cp deploy/homelab-agent.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now homelab-agent
```

---

## 7. 验证

```bash
systemctl status homelab-dashboard --no-pager
curl -sf http://127.0.0.1:9000/api/health && echo OK
curl -s http://127.0.0.1:9000/ | head -3
```

浏览器打开 `http://<服务器IP>:9000`，用 `.env` 里的密码登录。

> **直接手动运行**（不经 systemd）时，程序**不会自动读取 `.env`**，需要先 export：
> ```bash
> set -a; . ./.env; set +a   # 或手动 export 每个变量
> ./monitor
> ```
> systemd 通过 `EnvironmentFile=.env` 自动加载，无需手动 export。

---

## 8. 可选：MySQL

```bash
sudo apt install -y mariadb-server
sudo mysql_secure_installation
sudo mysql -e "CREATE DATABASE homelab CHARACTER SET utf8mb4; CREATE USER 'homelab'@'localhost' IDENTIFIED BY '密码'; GRANT ALL ON homelab.* TO 'homelab'@'localhost'; FLUSH PRIVILEGES;"
```

表结构由仪表盘启动时自动创建（`samples` / `probe_samples` / `users`）。

---

## 9. 可选：反向代理 + HTTPS

用 nginx 反代 `127.0.0.1:9000`，或直接 `https://monitor.example.com`。参考仓库外的基础设施配置（不在本仓库）。

---

## 10. 一键脚本

```bash
sudo bash deploy/bootstrap.sh
```

脚本会完成 1–6 步（依赖、Go、clone、编译、unit、启动），交互提示填写 `.env`。

---

## 常见问题

| 现象 | 原因 | 解决 |
|---|---|---|
| `go: command not found` | PATH 未生效 | `source ~/.bashrc` 或重开终端 |
| `dial tcp ... i/o timeout` 下载依赖 | 未设 GOPROXY | `go env -w GOPROXY=https://goproxy.cn,direct` |
| 页面 502 / 连接拒绝 | 服务没起 | `journalctl -u homelab-dashboard -e` |
| 登录提示「数据库未就绪」 | MySQL 未就绪 | 等 MySQL 起后再重启 dashboard（内置重连，最多 1 分钟） |
| 历史空白 | `.env` 没配 MySQL | 按第 8 步配好 |
