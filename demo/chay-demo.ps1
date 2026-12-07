# Chay demo multi-relay bang Docker va luu ket qua vao demo\ket-qua-may-ban.txt
$ErrorActionPreference = "Continue"
Set-Location (Join-Path $PSScriptRoot "..")
$log = Join-Path $PSScriptRoot "ket-qua-may-ban.txt"
"=== Bat dau $(Get-Date)" | Out-File $log -Encoding utf8

function Run-Log([string]$title, [scriptblock]$cmd) {
    $line = "=== $title"
    Write-Host $line -ForegroundColor Cyan
    $line | Out-File $log -Append -Encoding utf8
    & $cmd 2>&1 | ForEach-Object { $s = "$_"; Write-Host $s; $s | Out-File $log -Append -Encoding utf8 }
    "exit code: $LASTEXITCODE" | Out-File $log -Append -Encoding utf8
}

docker info *> $null
if ($LASTEXITCODE -ne 0) {
    $dd = Join-Path $Env:ProgramFiles "Docker\Docker\Docker Desktop.exe"
    if (Test-Path $dd) { Start-Process $dd }
    Write-Host "Dang doi Docker khoi dong (toi da 3 phut)..."
    for ($i = 0; $i -lt 90; $i++) {
        Start-Sleep -Seconds 2
        docker info *> $null
        if ($LASTEXITCODE -eq 0) { break }
    }
}

Run-Log "docker version" { docker version }
Run-Log "build" { docker compose -f demo/docker-compose.yml --progress plain build }
Run-Log "bench" { docker compose -f demo/docker-compose.yml run --rm bench }
Run-Log "don dep" { docker compose -f demo/docker-compose.yml down }
"=== Xong $(Get-Date)" | Out-File $log -Append -Encoding utf8
Write-Host "Xong. Ket qua da luu vao demo\ket-qua-may-ban.txt" -ForegroundColor Green
Read-Host "Nhan Enter de dong cua so"
