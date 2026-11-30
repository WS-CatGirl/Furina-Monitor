# 交叉编译脚本（Windows PowerShell）
# 用法：.\build.ps1            → 只编译本机平台
#       .\build.ps1 all        → 编译全部目标平台
#       .\build.ps1 all -Platforms "linux/arm64 windows/amd64"
param(
    [string]$Targets = "local",
    [string]$Platforms = ""
)
$ErrorActionPreference = "Stop"
$Out = if ($env:OUT) { $env:OUT } else { "dist" }
$Pkg = if ($env:PKG) { $env:PKG } else { "monitor" }

$env:CGO_ENABLED = "0"
New-Item -ItemType Directory -Force -Path "$Out\local" | Out-Null
& go build -trimpath -ldflags "-s -w" -o "$Out\local\$Pkg.exe" .
if ($LASTEXITCODE -ne 0) { throw "local build failed" }
Write-Host "built local -> $Out\local\$Pkg.exe"

if ($Targets -eq "all") {
    $list = if ($Platforms) { $Platforms -split '\s+' } else { @("windows/amd64","linux/amd64","linux/arm64","darwin/amd64","darwin/arm64") }
    foreach ($p in $list) {
        $parts = $p -split '/'
        $os = $parts[0]; $arch = $parts[1]
        $exe = if ($os -eq "windows") { "$Pkg.exe" } else { $Pkg }
        $dir = "$Out\$os-$arch"
        New-Item -ItemType Directory -Force -Path $dir | Out-Null
        $env:GOOS = $os; $env:GOARCH = $arch
        & go build -trimpath -ldflags "-s -w" -o "$dir\$exe" .
        if ($LASTEXITCODE -ne 0) { throw "build $os/$arch failed" }
        Write-Host "built $os/$arch -> $dir\$exe"
    }
}
