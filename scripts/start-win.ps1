# =============================================================
# Windows 本地一键启动：构建 -> 启动服务 -> 等探活通过 -> 打开页面
#
# 用法（在仓库根目录或任意位置执行）：
#   .\scripts\start-win.ps1              启动并打开浏览器
#   .\scripts\start-win.ps1 -NoBrowser   只启动，不开浏览器
#   .\scripts\start-win.ps1 -Port 18080  指定端口（覆盖 .env 里的 PORT）
#   .\scripts\start-win.ps1 -Stop        停止服务
#
# 依赖：Go（PATH 里找不到时会尝试 C:\Program Files\Go\bin\go.exe）
# =============================================================
param(
    [switch]$Stop,
    [switch]$NoBrowser,
    [int]$Port = 0
)

$ErrorActionPreference = 'Stop'

# 仓库根目录 = 本脚本所在目录的上一层
$Root = Split-Path -Parent $PSScriptRoot
$BinDir = Join-Path $Root 'bin'
$Exe = Join-Path $BinDir 'erp-server.exe'
$PidFile = Join-Path $BinDir 'server.pid'
$OutLog = Join-Path $BinDir 'server.log'
$ErrLog = Join-Path $BinDir 'server.err.log'

function Get-Port {
    if ($Port -gt 0) { return $Port }
    $envFile = Join-Path $Root '.env'
    if (Test-Path $envFile) {
        $line = Select-String -Path $envFile -Pattern '^\s*PORT\s*=\s*(\d+)' | Select-Object -First 1
        if ($line) { return [int]$line.Matches[0].Groups[1].Value }
    }
    return 8080
}

function Test-Health([int]$p) {
    try {
        $r = Invoke-WebRequest "http://127.0.0.1:$p/healthz" -UseBasicParsing -TimeoutSec 2
        return ($r.StatusCode -eq 200)
    } catch {
        return $false
    }
}

function Stop-Server {
    $stopped = $false
    if (Test-Path $PidFile) {
        $savedPid = Get-Content $PidFile | Select-Object -First 1
        $proc = Get-Process -Id $savedPid -ErrorAction SilentlyContinue
        if ($proc) {
            Stop-Process -Id $proc.Id -Force
            $stopped = $true
            Write-Host "[停止] 已结束进程 PID=$($proc.Id)"
        }
        Remove-Item $PidFile -Force -ErrorAction SilentlyContinue
    }
    # 兜底：按进程名找（例如 PID 文件丢了）
    $left = Get-Process -Name 'erp-server' -ErrorAction SilentlyContinue
    if ($left) {
        $left | Stop-Process -Force
        $stopped = $true
        Write-Host "[停止] 已按进程名结束 $($left.Count) 个 erp-server 进程"
    }
    if (-not $stopped) { Write-Host "[停止] 没有发现正在运行的服务" }
}

if ($Stop) {
    Stop-Server
    return
}

$portValue = Get-Port

# ---- 1) 已经在跑？直接开页面 ----
if (Test-Health $portValue) {
    Write-Host "[跳过] 服务已在运行：http://127.0.0.1:$portValue/"
} else {
    # ---- 2) 需要时构建 ----
    $goExe = (Get-Command go -ErrorAction SilentlyContinue).Source
    if (-not $goExe) {
        $candidate = 'C:\Program Files\Go\bin\go.exe'
        if (Test-Path $candidate) { $goExe = $candidate }
    }
    if (-not $goExe) {
        throw "找不到 go 命令。请把 Go 加入 PATH，或修改本脚本中的候选路径。"
    }

    $needBuild = -not (Test-Path $Exe)
    if (-not $needBuild) {
        $exeTime = (Get-Item $Exe).LastWriteTimeUtc
        $newer = Get-ChildItem -Path $Root -Recurse -Filter *.go |
            Where-Object { $_.FullName -notmatch '\\bin\\' -and $_.LastWriteTimeUtc -gt $exeTime } |
            Select-Object -First 1
        $needBuild = [bool]$newer
    }

    if ($needBuild) {
        Write-Host '[构建] 源码有更新，正在编译...'
        New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
        Push-Location $Root
        try {
            & $goExe build -o $Exe ./cmd/server
            if ($LASTEXITCODE -ne 0) { throw "编译失败（exit=$LASTEXITCODE）" }
        } finally {
            Pop-Location
        }
        Write-Host '[构建] 完成'
    }

    # ---- 3) 启动（后台运行，日志写 bin/）----
    Write-Host "[启动] $Exe"
    New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
    $env:PORT = "$portValue"
    $proc = Start-Process -FilePath $Exe -WorkingDirectory $Root -PassThru `
        -RedirectStandardOutput $OutLog -RedirectStandardError $ErrLog
    $proc.Id | Set-Content -Path $PidFile -Encoding ASCII

    # ---- 4) 等探活（最多 20 秒）----
    $ok = $false
    for ($i = 0; $i -lt 40; $i++) {
        Start-Sleep -Milliseconds 500
        if ($proc.HasExited) {
            Write-Host '[失败] 进程已退出，最后 10 行日志：'
            Get-Content $ErrLog -Tail 10 -ErrorAction SilentlyContinue
            throw "服务启动失败（PID=$($proc.Id)）"
        }
        if (Test-Health $portValue) { $ok = $true; break }
    }
    if (-not $ok) {
        Write-Host '[失败] 20 秒内未通过健康检查，最后 10 行日志：'
        Get-Content $ErrLog -Tail 10 -ErrorAction SilentlyContinue
        throw "服务未就绪，请检查数据库配置（.env 的 DB_DSN）"
    }
    Write-Host "[启动] 成功，PID=$($proc.Id)，日志：bin\server.err.log"
}

$url = "http://127.0.0.1:$portValue/"
Write-Host ''
Write-Host "  页面地址 : $url"
Write-Host "  演示账号 : admin / admin123"
Write-Host "  停止服务 : .\scripts\start-win.ps1 -Stop"
Write-Host ''

if (-not $NoBrowser) {
    Start-Process $url
}
