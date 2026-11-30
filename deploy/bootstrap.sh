#!/usr/bin/env bash
# Furina Monitor 一键部署脚本（全新 Debian 13）
# 用法：sudo bash deploy/bootstrap.sh [目标目录]
#   - 默认目标目录：/home/<调用用户的home>/monitor（若在仓库内运行则用当前目录）
#   - 需要 root（apt 安装 + systemd）
set -euo pipefail

GO_VER="${GO_VER:-1.24.13}"
REPO_URL="${REPO_URL:-ssh://git@git.ws-catgirl.top:2222/WS-CatGirl/Furina-Monitor.git}"
TARGET="${1:-}"

log() { echo -e "\033[1;36m[bootstrap]\033[0m $*"; }
die() { echo -e "\033[1;31m[bootstrap] 失败：$*\033[0m" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "请用 sudo 运行"
REAL_USER="${SUDO_USER:-}"
[ -n "$REAL_USER" ] || die "无法确定调用用户（SUDO_USER 为空）"
REAL_HOME="$(getent passwd "$REAL_USER" | cut -d: -f6)"

# 1. 基础依赖
log "安装基础依赖（git / curl / ca-certificates）"
apt-get update -qq
apt-get install -y -qq git curl ca-certificates
command -v go >/dev/null 2>&1 || log "检测到未安装 Go，稍后安装"

# 2. Go
if ! command -v go >/dev/null 2>&1 && [ ! -x /usr/local/go/bin/go ]; then
  ARCH="$(uname -m)"
  case "$ARCH" in
    x86_64) GO_ARCH=amd64 ;;
    aarch64|arm64) GO_ARCH=arm64 ;;
    *) die "不支持的架构：$ARCH" ;;
  esac
  log "安装 Go ${GO_VER}（${GO_ARCH}）"
  curl -fsSL "https://mirrors.aliyun.com/golang/go${GO_VER}.linux-${GO_ARCH}.tar.gz" -o /tmp/go.tgz
  tar -C /usr/local -xzf /tmp/go.tgz
  rm -f /tmp/go.tgz
fi
export PATH="/usr/local/go/bin:$PATH"
go version

# 3. 源码
if [ -f ./go.mod ] && grep -q '^module monitor' ./go.mod; then
  TARGET="$(pwd)"
  log "检测到当前目录已是仓库：$TARGET"
else
  TARGET="${TARGET:-$REAL_HOME/monitor}"
  log "克隆仓库到 $TARGET"
  mkdir -p "$(dirname "$TARGET")"
  git clone "$REPO_URL" "$TARGET"
fi
cd "$TARGET"

# 4. 环境变量
if [ ! -f .env ]; then
  cp .env.example .env
  chmod 600 .env
  log "已生成 .env，请填写密码后重新运行脚本（或继续启动后手动改）"
fi
chown -R "$REAL_USER":"$REAL_USER" "$TARGET" 2>/dev/null || true

# 5. 编译
log "编译（CGO_ENABLED=0）"
sudo -u "$REAL_USER" env PATH="/usr/local/go/bin:$PATH" \
  bash -c 'CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o monitor .'

# 6. systemd
log "安装 systemd 服务"
sed "s#/home/furina/monitor#$TARGET#g" deploy/homelab-dashboard.service > /etc/systemd/system/homelab-dashboard.service
systemctl daemon-reload
systemctl enable --now homelab-dashboard

sleep 2
log "完成。检查状态：systemctl status homelab-dashboard --no-pager"
log "访问：http://<服务器IP>:9000"
