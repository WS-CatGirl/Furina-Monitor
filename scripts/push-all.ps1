# 一键推送到所有远程（instrument: Furina-Monitor）
# 用法：在仓库根目录运行  .\scripts\push-all.ps1 [分支名]
param([string]$Branch = "main")

$ErrorActionPreference = "Continue"
$env:GIT_SSH_COMMAND = '"C:/Windows/System32/OpenSSH/ssh.exe" -o StrictHostKeyChecking=accept-new -o ConnectTimeout=15'

$remotes = git remote
if (-not $remotes) {
    Write-Host "没有配置远程" -ForegroundColor Red
    exit 1
}

$fail = 0
foreach ($r in $remotes) {
    Write-Host "=== $r ===" -ForegroundColor Cyan
    git push $r $Branch 2>&1 | Select-Object -Last 2
    if ($LASTEXITCODE -ne 0) {
        Write-Host "!! 推送失败: $r" -ForegroundColor Red
        $fail++
    }
}

if ($fail -gt 0) {
    Write-Host "`n有 $fail 个远程推送失败" -ForegroundColor Yellow
    exit 1
}
Write-Host "`n全部远程推送完成 ✨" -ForegroundColor Green
