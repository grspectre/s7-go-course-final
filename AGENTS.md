# AGENTS.md

Заметки для агентов и разработчиков об окружении и проверках этого репозитория.

## Окружение

- **Go**: `1.27.0` (Windows, `amd64`).
- **C-компилятор (GCC / MinGW-w64)**: `C:\mingw64\bin\gcc.exe`
  (версия `gcc 16.2.0`, UCRT, POSIX, SEH).
  По умолчанию он **не добавлен в `PATH`**, поэтому для режима `-race` и любого
  cgo-кода его нужно подключить вручную.
- **protoc**: `C:\Users\grspe\AppData\Local\Temp\opencode\protoc\bin\protoc.exe`
  (libprotoc 36.2). Плагины `protoc-gen-go` и `protoc-gen-go-grpc` лежат в
  `C:\Users\grspe\go\bin`.
- **Docker**: установлен (`docker`), но daemon может быть не запущен.

## Переменные окружения для `-race`

PowerShell:

```powershell
$env:PATH = "C:\mingw64\bin;" + $env:PATH
$env:CGO_ENABLED = "1"
go test -race ./...
```

bash / Git Bash:

```bash
export PATH="/c/mingw64/bin:$PATH"
CGO_ENABLED=1 go test -race ./...
```

## Стандартные проверки

```bash
go build ./...
go vet ./...
go test ./...
gofmt -l .          # должно быть пусто
```

Полный прогон с детектором гонок (после настройки GCC, см. выше):

```bash
CGO_ENABLED=1 go test -race ./...
```

## Генерация gRPC-кода

```bash
$env:PATH = "C:\Users\grspe\AppData\Local\Temp\opencode\protoc\bin;C:\Users\grspe\go\bin;" + $env:PATH
protoc --proto_path=proto \
  --go_out=gen --go_opt=paths=source_relative \
  --go-grpc_out=gen --go-grpc_opt=paths=source_relative \
  proto/ledger/v1/ledger.proto
```

## Структура проекта

- `proto/ledger/v1/ledger.proto` — контракт gRPC Gateway ↔ Ledger.
- `gen/ledger/v1/` — сгенерированный Go-код (не редактировать вручную).
- `services/ledger` — gRPC-сервис: `domain`, `usecase`, `repository/{postgres,memory}`,
  `cache/{,redis}`, `transport/grpc`.
- `services/gateway` — HTTP API: `auth`, `client/grpc`, `transport/http`, `api/openapi.yaml`.
- `deploy/ansible` — развёртывание на VDS: `roles/{docker,app,nginx}`,
  `playbook.yml`, `group_vars/all.yml`.
- `scripts/apps-script/Code.gs` — шаблон для Google Таблиц.
- `scripts/coverage.{sh,ps1}` — генерация `cover.out` и `coverage.html`.
- `tools/migrate` — применение Goose-миграций.

Проект использует один общий модуль `s7-go-course-final`; сервисы собираются в
независимые бинарники и общаются строго по gRPC.

## Покрытие тестами

```bash
# PowerShell
.\scripts\coverage.ps1            # cover.out + coverage.html
.\scripts\coverage.ps1 -Race      # + детектор гонок

# bash / Git Bash
./scripts/coverage.sh
./scripts/coverage.sh --race
```

Скрипт сам добавляет `C:\mingw64\bin` в `PATH` для `-Race`. Покрытие
считается по `services/*/internal/...` (без сгенерированного кода).

Ожидаемые значения: **66.2%** на unit-тестах и **80.6%** с поднятыми
PostgreSQL и Redis (см. ниже).

## Интеграционные тесты

Тесты `repository/postgres` и `cache/redis` без переменных окружения
пропускаются. Чтобы прогнать их по-настоящему:

```powershell
docker compose up -d postgres redis

$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5432/s7ledger?sslmode=disable"
$env:GOOSE_DRIVER = "postgres"
$env:GOOSE_DBSTRING = $env:DATABASE_URL
$env:GOOSE_MIGRATION_DIR = "services/ledger/migrations"
go run ./tools/migrate up

$env:REDIS_ADDR = "localhost:6379"
go test -count=1 ./services/ledger/internal/repository/postgres/... ./services/ledger/internal/cache/redis/...
```

## Ansible

Плейбук проверяется без сервера — синтаксис, список задач и линтер:

```bash
# из WSL2 / Linux (Ansible не работает как control node на Windows)
cd deploy/ansible
cp hosts.ini.example hosts.ini
ansible-galaxy collection install -r requirements.yml
ansible-playbook -i hosts.ini playbook.yml --syntax-check
ansible-playbook -i hosts.ini playbook.yml --list-tasks
ansible-lint playbook.yml        # профиль production, 0 нарушений
```


