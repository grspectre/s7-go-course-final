#!/usr/bin/env bash
# =============================================================================
# Генерация отчёта о покрытии тестами.
#
# Использование:
#   ./scripts/coverage.sh              # обычный прогон
#   ./scripts/coverage.sh --race       # прогон с детектором гонок
#
# Результат:
#   cover.out       — профиль покрытия (стандартный формат Go)
#   coverage.html   — HTML-отчёт с построчной разметкой
# =============================================================================
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

GO_FLAGS=()
if [[ "${1:-}" == "--race" ]]; then
    GO_FLAGS+=("-race")
    export CGO_ENABLED=1
fi

# Покрытие считаем по прикладным пакетам: сгенерированный код и main-функции
# без тестов только занижают общий процент.
COVER_PKGS="./services/gateway/internal/...,./services/ledger/internal/..."

echo "==> go test ${GO_FLAGS[*]:-} -coverprofile=cover.out -coverpkg=$COVER_PKGS ./..."
go test "${GO_FLAGS[@]}" -coverprofile=cover.out -covermode=atomic -coverpkg="$COVER_PKGS" ./...

echo "==> go tool cover -html=cover.out -o coverage.html"
go tool cover -html=cover.out -o coverage.html

echo
echo "Итоговое покрытие по пакетам:"
go tool cover "-func=cover.out" | tail -n 1

echo
echo "Отчёты готовы:"
echo "  $(pwd)/cover.out"
echo "  $(pwd)/coverage.html"
