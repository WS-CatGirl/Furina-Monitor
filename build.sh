#!/usr/bin/env bash
# 交叉编译脚本（Linux / macOS 本地执行，或任何装了 Go 的机器）
# 用法：./build.sh            → 只编译本机平台
#       ./build.sh all        → 编译全部目标平台
#       PLATFORMS="linux/arm64 windows/amd64" ./build.sh all
set -euo pipefail

OUT="${OUT:-dist}"
PKG="${PKG:-monitor}"

all_platforms() {
  echo "windows/amd64 linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"
}

targets="${1:-local}"
if [ "$targets" = "all" ]; then
  list="${PLATFORMS:-$(all_platforms)}"
else
  list=""
fi

CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$OUT/local/$PKG" .
echo "built local -> $OUT/local/$PKG"

if [ -n "$list" ]; then
  for p in $list; do
    os="${p%%/*}"
    arch="${p##*/}"
    exe="$PKG"
    [ "$os" = "windows" ] && exe="$PKG.exe"
    mkdir -p "$OUT/$os-$arch"
    GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 \
      go build -trimpath -ldflags "-s -w" -o "$OUT/$os-$arch/$exe" .
    echo "built $os/$arch -> $OUT/$os-$arch/$exe"
  done
fi
