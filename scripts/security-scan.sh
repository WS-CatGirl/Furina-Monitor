#!/usr/bin/env bash
# security-scan.sh — 扫描仓库中的硬编码敏感信息
#
# 用法：bash scripts/security-scan.sh [目录]
# 退出码：0 = 干净；1 = 发现疑似敏感信息
#
# 检测三类特征：
#   1. 长十六进制串（≥32 位）——密码/token/secret 的常见形态
#   2. 赋值语句中带引号的字面量（password/secret/token = "xxx"）
#   3. 私钥块（BEGIN ... PRIVATE KEY）
#
# 白名单：.env.example、*.md（文档占位符）、vendor/、dist/、tools/、assets/

set -euo pipefail
ROOT="${1:-.}"
cd "$ROOT"

fail=0
report() { echo "  ✗ $1"; fail=1; }

EXCLUDES=(
  --exclude-dir=.git --exclude-dir=vendor --exclude-dir=node_modules
  --exclude-dir=dist --exclude-dir=tools --exclude-dir=assets
  --exclude-dir=backup-* --exclude=.env.example --exclude='*.md'
)

echo "== 1/3 检测长十六进制串（≥32 位）=="
# 只扫源码与配置；.env 不扫描（本地存在但被 ignore）
hex=$(grep -rInE --include='*.go' --include='*.js' --include='*.html' \
  --include='*.css' --include='*.yml' --include='*.yaml' --include='*.json' \
  --include='*.sh' --include='*.toml' --include='*.conf' \
  "${EXCLUDES[@]}" \
  -e '["'\'']?[0-9a-fA-F]{32,}["'\'']?' . 2>/dev/null || true)
if [ -n "$hex" ]; then
  echo "$hex" | while IFS= read -r line; do
    case "$line" in
      # 允许：git 提交哈希、SHA 注释、Bcrypt 等（无法可靠区分时列出人工确认）
      *) report "疑似长 hex：$line" ;;
    esac
  done
  # 允许常见误报：commit hash（40 位 hex 且前面是 commit/tree/）在 README/md 已被排除
  hex_real=$(echo "$hex" | grep -vE '(commit|tree|parent)[ :=]' | grep -vE '^\s*//' | grep -vE '#[0-9a-fA-F]{6,8}' || true)
  if [ -n "$hex_real" ]; then fail=1; fi
fi
[ -z "$hex" ] && echo "  ✓ 无"

echo "== 2/3 检测赋值字面量 =="
lit=$(grep -rInE --include='*.go' --include='*.js' --include='*.html' \
  --include='*.yml' --include='*.yaml' --include='*.sh' --include='*.conf' \
  "${EXCLUDES[@]}" \
  -e '(password|passwd|pwd|secret|token|apikey|api_key|access_key)[[:space:]]*[:=][[:space:]]*"[^"]{6,}"' \
  -e "(password|passwd|pwd|secret|token|apikey|api_key|access_key)[[:space:]]*[:=][[:space:]]*'[^']{6,}'" \
  . 2>/dev/null || true)
if [ -n "$lit" ]; then
  echo "$lit" | while IFS= read -r line; do report "疑似硬编码字面量：$line"; done
  fail=1
else
  echo "  ✓ 无"
fi

echo "== 3/3 检测私钥块 =="
keys=$(grep -rIln --exclude-dir=.git --exclude-dir=vendor --exclude-dir=dist \
  --exclude-dir=tools --exclude-dir=assets \
  -e 'BEGIN [A-Z ]*PRIVATE KEY' . 2>/dev/null || true)
if [ -n "$keys" ]; then
  echo "$keys" | while IFS= read -r f; do report "私钥文件：$f"; done
  fail=1
else
  echo "  ✓ 无"
fi

echo
if [ "$fail" -ne 0 ]; then
  echo "❌ 发现疑似敏感信息，请改为环境变量或移出仓库。"
  exit 1
fi
echo "✅ 未发现硬编码敏感信息。"
