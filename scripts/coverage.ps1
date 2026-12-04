# =============================================================================
# Генерация отчёта о покрытии тестами (PowerShell, Windows).
#
# Использование:
#   .\scripts\coverage.ps1            # обычный прогон
#   .\scripts\coverage.ps1 -Race      # прогон с детектором гонок
#
# Результат:
#   cover.out       — профиль покрытия (стандартный формат Go)
#   coverage.html   — HTML-отчёт с построчной разметкой
#
# Для -Race нужен C-компилятор: GCC добавлен в PATH автоматически, если он
# лежит в C:\mingw64\bin (см. AGENTS.md).
# =============================================================================
param(
    [switch]$Race
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$runFlags = @("-coverprofile=cover.out", "-covermode=atomic", "./...")
$coverPkgs = "./services/gateway/internal/...,./services/ledger/internal/..."
$runFlags += "-coverpkg=$coverPkgs"
if ($Race) {
    if (Test-Path "C:\mingw64\bin") {
        $env:PATH = "C:\mingw64\bin;" + $env:PATH
    }
    $env:CGO_ENABLED = "1"
    $runFlags = @("-race") + $runFlags
}

Write-Host "==> go test $($runFlags -join ' ')"
& go test @runFlags
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "==> go tool cover -html=cover.out -o coverage.html"
& go tool cover "-html=cover.out" "-o" "coverage.html"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host ""
Write-Host "Итоговое покрытие:"
& go tool cover "-func=cover.out" | Select-Object -Last 1

Write-Host ""
Write-Host "Отчёты готовы:"
Write-Host "  $(Join-Path $root 'cover.out')"
Write-Host "  $(Join-Path $root 'coverage.html')"
