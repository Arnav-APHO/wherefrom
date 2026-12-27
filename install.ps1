$ErrorActionPreference = 'Stop'

$Repo = 'Arnav-APHO/wherefrom'
$BaseUrl = "https://github.com/$Repo/releases/latest/download"
$Asset = 'wherefrom-windows-amd64.exe'
$InstallDir = Join-Path $env:LOCALAPPDATA 'Programs\wherefrom'
$Dest = Join-Path $InstallDir 'wherefrom.exe'

$TmpDir = Join-Path $env:TEMP ("wherefrom-install-" + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Force -Path $TmpDir, $InstallDir | Out-Null

try {
    Write-Host "Downloading wherefrom..."
    $BinTmp = Join-Path $TmpDir $Asset
    $SumsTmp = Join-Path $TmpDir 'checksums.txt'
    Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $BinTmp -UseBasicParsing
    Invoke-WebRequest -Uri "$BaseUrl/checksums.txt" -OutFile $SumsTmp -UseBasicParsing

    $Expected = (Get-Content $SumsTmp | Where-Object { $_ -match "\s$([regex]::Escape($Asset))\s*$" } | Select-Object -First 1) -split '\s+' | Select-Object -First 1
    if ($Expected) {
        $Actual = (Get-FileHash -Path $BinTmp -Algorithm SHA256).Hash.ToLower()
        if ($Actual -ne $Expected.ToLower()) {
            throw "Checksum mismatch for $Asset (expected $Expected, got $Actual)"
        }
    }

    Stop-Process -Name 'wherefrom' -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 200
    Copy-Item -Path $BinTmp -Destination $Dest -Force

    $UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (-not $UserPath) { $UserPath = '' }
    $Parts = $UserPath -split ';' | Where-Object { $_ -ne '' }
    if ($Parts -notcontains $InstallDir) {
        [Environment]::SetEnvironmentVariable('Path', (($Parts + $InstallDir) -join ';'), 'User')
        $env:PATH = "$InstallDir;$env:PATH"
    }

    & $Dest context-menu install | Out-Null

    Write-Host ""
    Write-Host "Installed wherefrom to $Dest"
    Write-Host "Right-click any file -> 'Where is this from?' (Windows 11: Show more options)"
    Write-Host "CLI: wherefrom scan  |  wherefrom ui  |  wherefrom status"
} finally {
    Remove-Item -Recurse -Force $TmpDir -ErrorAction SilentlyContinue
}
