# Система аналитики личных трат

Итоговый проект курса: микросервисная система учёта личных финансов с
Clean Architecture, gRPC между сервисами, PostgreSQL, Redis и HTTP API
с JWT-авторизацией. Разворачивается на одиночный VDS одной командой
Ansible (Docker Compose + Nginx + Let's Encrypt), а пользовательский
интерфейс — Google Таблицы через Apps Script.

Проект вырос из ДЗ №7 (`hw07-ledger` + `hw07-gateway`): проверенная
бизнес-логика (валидация, лимиты бюджетов, отчёты, кэширование, миграции)
перенесена и разделена по слоям Clean Architecture, а взаимодействие между
сервисами переведено на gRPC.

- Работающий стенд: `https://go-course.shanaurin.ru/ping`
- Интерактивный Swagger UI: `https://go-course.shanaurin.ru/swagger/`
- Спецификация API: [`services/gateway/api/openapi.yaml`](services/gateway/api/openapi.yaml) (также доступна по адресу `https://go-course.shanaurin.ru/openapi.yaml`)
- Google Таблицы: [Шаблон Google Таблицы](https://docs.google.com/spreadsheets/d/11vz3qYHCad-eiLzS6PopwiGav9C81zfUdTkP0Xf-OZM/edit?usp=sharing) (скрипт: [`scripts/apps-script/Code.gs`](scripts/apps-script/Code.gs))
- Видеодемонстрация работы: [Яндекс.Диск](https://disk.yandex.ru/i/Ct3e8riY-4-64Q)
- Сценарий демонстрации: [`docs/DEMO.md`](docs/DEMO.md)

---

## Что умеет система

| Возможность | Где реализовано |
|---|---|
| Бюджеты по категориям с UPSERT | `POST /api/budgets`, Ledger + PostgreSQL |
| Транзакции с проверкой лимита (409 при превышении) | `POST /api/transactions` |
| Сводный отчёт с **процентом выполнения бюджета** | `GET /api/reports/summary` |
| **Конкурентный bulk-импорт** (worker pool на горутинах) | `POST /api/transactions/bulk` |
| CSV-импорт и экспорт с построчной валидацией | `/api/transactions/import`, `/api/transactions/export` |
| TTL-кэш отчётов и бюджетов в Redis | `internal/cache/redis` |
| JWT-авторизация (HS256) | `POST /api/auth/login`, middleware |
| Разделение на gRPC-сервисы | `services/ledger` (gRPC) + `services/gateway` (HTTP) |
| Миграции схемы (Goose) | `services/ledger/migrations` |
| Развёртывание на VDS | `deploy/ansible` (Docker, Nginx, certbot) |
| UI в Google Таблицах | `scripts/apps-script/Code.gs` |

---

## Архитектура

```text
Клиент (curl / Google Таблицы)
        │  HTTPS + JWT
        ▼
┌──────────────────────────────────────────────┐
│ Nginx (VDS): TLS Let's Encrypt, reverse proxy│
└──────────────────┬───────────────────────────┘
                   │ http://127.0.0.1:8080
                   ▼
┌─────────────────────────────┐
│ Gateway (services/gateway)  │  HTTP API, JWT (HS256), DTO, middleware
│  internal/auth              │  выдача/проверка токена
│  internal/client/grpc       │  gRPC-клиент к Ledger
│  internal/transport/http    │  хендлеры, маппинг gRPC -> HTTP
└──────────────┬──────────────┘
               │ gRPC (proto/ledger/v1/ledger.proto)
               ▼
┌─────────────────────────────┐
│ Ledger (services/ledger)    │  бизнес-логика, gRPC-сервер
│  internal/domain            │  модели, валидация, доменные ошибки
│  internal/usecase           │  лимиты, отчёты, CSV, bulk worker pool
│  internal/repository/…      │  PostgreSQL (pgx) / in-memory
│  internal/cache/redis       │  TTL-кэш отчётов и бюджетов
│  internal/transport/grpc    │  gRPC-сервер, маппинг ошибок
└──────┬───────────────┬──────┘
       │               │
       ▼               ▼
  PostgreSQL         Redis
```

### Слои и зависимости

- **domain** — модели `Transaction`, `Budget`, `ReportSummary`, валидация,
  нормализация категорий, парсинг дат, доменные ошибки. Не зависит от
  инфраструктуры.
- **usecase** — бизнес-правила (проверка лимита, расчёт отчётов, CSV
  импорт/экспорт, массовое добавление). Зависит только от интерфейсов
  `Repository` и `Cache`.
- **repository/postgres** — реализация хранилища на PostgreSQL
  (`pgx/v5/stdlib`, пул соединений), атомарная проверка лимита в транзакции.
- **repository/memory** — in-memory реализация для unit-тестов.
- **cache/redis** — TTL-кэш (`go-redis/v9`), безопасен без Redis.
- **transport/grpc** — gRPC-сервер и маппинг доменных ошибок в status codes.
- **Gateway** — HTTP-слой: DTO, JWT-middleware, логирование, Content-Type,
  маппинг gRPC status codes в HTTP-коды.

### Соответствие HTTP-кодов

| gRPC code            | HTTP | Пример                         |
|----------------------|------|--------------------------------|
| `InvalidArgument`    | 400  | невалидная сумма/категория/дата |
| `FailedPrecondition` | 409  | превышение бюджета              |
| `Unauthenticated`    | 401  | нет/невалидный JWT             |
| `NotFound`           | 404  | неизвестный путь                |
| `Internal`           | 500  | ошибка БД                       |

### Бизнес-правила

1. **Лимит бюджета.** Транзакция отклоняется (HTTP 409, `{"error":"budget
   exceeded"}`), если сумма трат по категории превысила бы лимит. Проверка
   атомарна: в PostgreSQL — `SELECT ... FOR UPDATE` в транзакции, в in-memory
   реализации — под блокировкой. Ровно на границе лимита добавление разрешено.
2. **Отчёт с выполнением бюджета.** Для каждой категории считается
   `total`, `limit`, `budget_usage_percent` (`total / limit * 100`) и
   `over_budget`. Категории, по которым задан бюджет, но ещё нет трат,
   попадают в отчёт с нулевыми значениями. Итоговые `total_limit` и
   `budget_usage_percent` считаются по всему отчёту.
3. **Нормализация категорий.** Категории обрезаются и приводятся к нижнему
   регистру, поэтому «Еда», «ЕДА» и « еда » — одна категория.
4. **Даты.** Принимаются `YYYY-MM-DD` и RFC3339; допустимый год — 1970..2100.
   Пустая дата — текущий день.

---

## Структура репозитория

```text
s7-go-course-final/
├── proto/ledger/v1/ledger.proto   # контракт gRPC Gateway <-> Ledger
├── gen/ledger/v1/                 # сгенерированный Go-код (pb.go, _grpc.pb.go)
├── services/
│   ├── ledger/
│   │   ├── cmd/ledger/main.go
│   │   ├── internal/
│   │   │   ├── domain/            # модели, валидация, ошибки
│   │   │   ├── usecase/           # бизнес-логика, CSV, bulk worker pool
│   │   │   ├── repository/
│   │   │   │   ├── postgres/      # pgx + пул соединений
│   │   │   │   └── memory/        # in-memory для тестов
│   │   │   ├── cache/redis/       # TTL-кэш
│   │   │   └── transport/grpc/    # gRPC-сервер
│   │   ├── migrations/            # Goose SQL-миграции
│   │   ├── testsupport/           # in-process сервер для тестов
│   │   └── Dockerfile
│   └── gateway/
│       ├── cmd/gateway/main.go
│       ├── internal/
│       │   ├── client/grpc/       # gRPC-клиент к Ledger
│       │   ├── auth/              # JWT HS256
│       │   └── transport/http/    # хендлеры, DTO, middleware
│       ├── api/openapi.yaml       # OpenAPI 3.0
│       └── Dockerfile
├── deploy/ansible/                # развёртывание на VDS (Docker + Nginx + TLS)
│   ├── playbook.yml
│   ├── hosts.ini.example
│   ├── group_vars/all.yml
│   └── roles/{docker,app,nginx}
├── docs/DEMO.md                   # сценарий демонстрации и сдачи
├── scripts/
│   ├── apps-script/Code.gs        # шаблон для Google Таблиц
│   ├── coverage.sh                # cover.out + coverage.html (bash)
│   └── coverage.ps1               # то же для Windows
├── tools/migrate/                 # применитель миграций Goose
├── docker-compose.yml
├── .env.example
├── go.mod
└── README.md
```

Проект использует **один общий модуль** `s7-go-course-final`; сервисы
собираются в независимые бинарники (`./services/ledger/cmd/ledger`,
`./services/gateway/cmd/gateway`) и общаются строго по gRPC.

---

## Быстрый старт (Docker Compose)

```bash
cp .env.example .env
# для доступа к Gateway с хоста:
#   GATEWAY_BIND=0.0.0.0  (в .env)
docker compose up --build
```

Поднимаются: `postgres`, `redis`, `migrate` (применяет миграции и
завершается), `ledger` (gRPC :50051), `gateway` (HTTP :8080).

### Проверка

```bash
# 1. Публичный ping
curl http://localhost:8080/ping

# 2. Получение JWT
TOKEN=$(curl -s -X POST http://localhost:8080/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin"}' | jq -r .token)

# 3. Бюджет
curl -X POST http://localhost:8080/api/budgets \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"category":"еда","limit":5000}'

# 4. Транзакция
curl -X POST http://localhost:8080/api/transactions \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"amount":1500.5,"category":"еда","description":"Супермаркет","date":"2026-05-01"}'

# 5. Отчёт с процентом выполнения бюджета
curl "http://localhost:8080/api/reports/summary?from=2026-05-01&to=2026-05-31" \
  -H "Authorization: Bearer $TOKEN"
```

Ответ отчёта (фрагмент):

```json
{
  "from": "2026-05-01",
  "to": "2026-05-31",
  "total": 1500.5,
  "total_limit": 5000,
  "budget_usage_percent": 30.01,
  "by_category": [
    {
      "category": "еда",
      "total": 1500.5,
      "limit": 5000,
      "budget_usage_percent": 30.01,
      "over_budget": false
    }
  ]
}
```

---

## Локальный запуск без Docker

Требуются PostgreSQL и Redis (например, `docker compose up -d postgres redis`).

```bash
cp .env.example .env
# экспортируйте переменные окружения удобным способом, например:
#   PowerShell: Get-Content .env | ...  (или задайте вручную)
#   bash:       export $(grep -v '^#' .env | xargs)

# Миграции
go run ./tools/migrate up

# Ledger (gRPC :50051)
go run ./services/ledger/cmd/ledger

# Gateway (HTTP :8080) — в отдельном терминале
go run ./services/gateway/cmd/gateway
```

---

## Переменные окружения

| Переменная          | По умолчанию              | Назначение                                    |
|---------------------|---------------------------|-----------------------------------------------|
| `DATABASE_URL`      | —                         | DSN PostgreSQL (приоритет над `DB_*`)         |
| `DB_HOST`           | `localhost`               | хост PostgreSQL                               |
| `DB_PORT`           | `5432`                    | порт PostgreSQL                               |
| `DB_USER`           | `postgres`                | пользователь                                  |
| `DB_PASS`           | `postgres`                | пароль                                        |
| `DB_NAME`           | `s7ledger`                | имя базы                                      |
| `DB_SSLMODE`        | `disable`                 | режим SSL                                     |
| `REDIS_ADDR`        | `localhost:6379`          | адрес Redis                                   |
| `REDIS_DB`          | `0`                       | номер базы Redis                              |
| `REDIS_PASSWORD`    | —                         | пароль Redis                                  |
| `REDIS_BIND`        | `127.0.0.1`               | интерфейс публикации порта Redis              |
| `DB_BIND`           | `127.0.0.1`               | интерфейс публикации порта PostgreSQL         |
| `LEDGER_GRPC_PORT`  | `50051`                   | порт gRPC-сервера Ledger                       |
| `LEDGER_GRPC_LISTEN_ADDR` | —                   | необязательный полный адрес прослушивания (переопределяет порт) |
| `LEDGER_GRPC_ADDR`  | `localhost:50051`         | адрес Ledger для Gateway                      |
| `GATEWAY_BIND`      | `127.0.0.1`               | интерфейс публикации HTTP-шлюза               |
| `GATEWAY_PORT`      | `8080`                    | порт HTTP-шлюза (`PORT` — устаревший псевдоним) |
| `JWT_SECRET`        | `change-me-in-production` | секрет подписи HS256                          |
| `JWT_TTL`           | `24h`                     | время жизни токена                            |
| `AUTH_USER`         | `admin`                   | логин для `/api/auth/login`                   |
| `AUTH_PASSWORD`     | `admin`                   | пароль для `/api/auth/login`                  |

---

## HTTP API

Полная спецификация: [`services/gateway/api/openapi.yaml`](services/gateway/api/openapi.yaml).

| Метод | Путь                        | Auth | Назначение                          |
|-------|-----------------------------|------|-------------------------------------|
| GET   | `/ping`                     | —    | проверка доступности                |
| POST  | `/api/auth/login`           | —    | выдача JWT (HS256)                  |
| GET   | `/api/budgets`              | JWT  | список бюджетов (`[]` если пусто)   |
| POST  | `/api/budgets`              | JWT  | создать/обновить бюджет (UPSERT)    |
| GET   | `/api/transactions`         | JWT  | список транзакций                   |
| POST  | `/api/transactions`         | JWT  | добавить транзакцию (проверка лимита) |
| POST  | `/api/transactions/bulk`    | JWT  | **конкурентный** bulk-импорт (worker pool) |
| POST  | `/api/transactions/import`  | JWT  | импорт из JSON-массива или CSV      |
| GET   | `/api/transactions/export`  | JWT  | экспорт всех транзакций в CSV       |
| GET   | `/api/reports/summary`      | JWT  | отчёт за `from`..`to` + % бюджета   |

Ошибки всегда в едином формате:

```json
{"error": "budget exceeded"}
```

Публичными остаются только `GET /ping`, `POST /api/auth/login` и сама
документация; все `/api/*` защищены JWT (`Authorization: Bearer <token>`).

### Конкурентный bulk-импорт

Эндпоинт `POST /api/transactions/bulk` пишет пачку транзакций **пулом
горутин** в сервисе Ledger:

- задачи складываются в буферизованный канал, фиксированный пул воркеров
  (по умолчанию 4, максимум 16) читает их конкурентно;
- результаты собираются по индексу, поэтому порядок и индексы ошибок
  соответствуют исходному массиву;
- отмена HTTP-запроса клиентом пробрасывается через `context.Context` и
  прерывает обработку;
- бизнес-правило лимита бюджета соблюдается и при параллельной записи.

```bash
curl -X POST http://localhost:8080/api/transactions/bulk \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{
        "workers": 8,
        "transactions": [
          {"amount":100,"category":"еда","date":"2026-05-01"},
          {"amount":250,"category":"транспорт","date":"2026-05-02"},
          {"amount":0,"category":"еда"}
        ]
      }'
```

Ответ — тот же формат, что и у импорта: `imported`, `errors` (с `index`),
`imported_count`, `failed_count`.

### Массовый импорт (JSON и CSV)

```bash
# CSV
curl -X POST http://localhost:8080/api/transactions/import \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"csv":"date,category,amount,description\n2026-05-01,еда,100,Обед\n2026-05-02,транспорт,200,Такси\n"}'

# Массив JSON
curl -X POST http://localhost:8080/api/transactions/import \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"transactions":[{"amount":100,"category":"еда","date":"2026-05-01"}]}'
```

Строки с ошибками не прерывают импорт: они попадают в `errors` с номером.

---

## gRPC-контракт

Контракт описан в [`proto/ledger/v1/ledger.proto`](proto/ledger/v1/ledger.proto).
RPC-методы: `SetBudget`, `ListBudgets`, `AddTransaction`, `ListTransactions`,
`GetReportSummary`, `BulkAddTransactions`, `ImportTransactions`,
`ImportTransactionsCSV`, `ExportTransactionsCSV`.

Перегенерация кода (нужны `protoc`, `protoc-gen-go`, `protoc-gen-go-grpc`):

```bash
protoc --proto_path=proto \
  --go_out=gen --go_opt=paths=source_relative \
  --go-grpc_out=gen --go-grpc_opt=paths=source_relative \
  proto/ledger/v1/ledger.proto
```

Установка плагинов:

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
```

---

## Миграции (Goose)

SQL-миграции лежат в `services/ledger/migrations`. Применить их можно
контейнером `migrate` (см. compose) или локально:

```bash
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/s7ledger?sslmode=disable"
export GOOSE_MIGRATION_DIR="services/ledger/migrations"

go run ./tools/migrate up       # применить
go run ./tools/migrate status   # статус
go run ./tools/migrate down     # откатить
```

Можно также использовать CLI Goose напрямую:

```bash
go install github.com/pressly/goose/v3/cmd/goose@latest
goose -dir services/ledger/migrations postgres "$DATABASE_URL" up
```

---

## Кэширование (Redis)

- Сводный отчёт: ключ `report:summary:<YYYY-MM-DD>:<YYYY-MM-DD>`, TTL **30 секунд**,
  логи `cache hit` / `cache miss -> set`.
- Список бюджетов: ключ `budgets:all`, TTL **20 секунд**.
- Инвалидация: добавление транзакции/импорт сбрасывают кэш отчётов;
  изменение бюджета сбрасывает кэш бюджетов.
- Если Redis недоступен, сервис работает без кэша.

---

## Развёртывание на VDS (Ansible)

Требуется один сервер с Ubuntu 22.04/24.04 или Debian 12, домен с A-записью
на IP сервера и SSH-доступ. Ansible запускается с локальной машины.

### 1. Подготовка

```bash
cd deploy/ansible
cp hosts.ini.example hosts.ini      # вписать IP сервера и SSH-пользователя
$EDITOR group_vars/all.yml          # домен, e-mail для Let's Encrypt, секреты
```

`group_vars/all.yml` — единственное место, где задаются домен
(`go-course.shanaurin.ru`), e-mail для certbot и все секреты. Для сдачи проекта
секреты можно держать прямо там; для «взрослого» варианта — в
`ansible-vault`.

Установить коллекции (нужны `community.general` и `ansible.posix`):

```bash
ansible-galaxy collection install -r requirements.yml
```

**Важно:** Ansible не работает как control node на Windows. Запускайте
плейбук из WSL2 или с Linux/macOS-машины (нужен `rsync` для доставки кода).

### 2. Запуск

```bash
ansible-playbook -i hosts.ini playbook.yml
```

Что произойдёт на сервере:

1. обновление пакетов, установка базовых утилит и часового пояса;
2. файл подкачки 2 ГБ — страховка от OOM при сборке Go-образов на дешёвом VDS;
3. установка Docker Engine и Docker Compose V2 из официального репозитория;
4. копирование проекта в `/opt/s7-ledger`, рендер `.env` из шаблона;
5. `docker compose build && up -d` (PostgreSQL, Redis, миграции, Ledger, Gateway);
6. установка Nginx и **certbot**: выпуск сертификата Let's Encrypt для домена
   через webroot-челлендж;
7. конфигурация reverse proxy `https://<домен> -> 127.0.0.1:8080`;
8. firewall (`ufw`): открыты только 22, 80, 443;
9. smoke-тест `https://<домен>/ping`.

Повторный запуск идемпотентен: сертификат повторно не запрашивается
(`--keep-until-expiring`), контейнер миграций пересоздаётся (Goose пропускает
уже применённые версии), образы пересобираются, контейнеры перезапускаются.

### 3. Проверка

```bash
curl https://go-course.shanaurin.ru/ping
# {"status":"ok"}
```

Порты PostgreSQL (5432) и Redis (6379) наружу не публикуются: в
`docker-compose.yml` они привязаны к `127.0.0.1`. Gateway тоже слушает
`127.0.0.1:8080`, а публикует его только Nginx.

### Структура `deploy/ansible`

```text
deploy/ansible/
├── ansible.cfg            # настройки Ansible (inventory, pipelining)
├── playbook.yml           # основной плейбук: docker -> app -> nginx
├── hosts.ini.example      # инвентарь: IP и SSH-пользователь
├── requirements.yml       # коллекции community.general, ansible.posix
├── group_vars/all.yml     # домен, e-mail, секреты, параметры
└── roles/
    ├── docker/            # Docker Engine + Compose V2
    ├── app/               # доставка кода, .env, docker compose up
    └── nginx/             # Nginx, certbot, HTTPS, ufw
```

---

## Google Таблицы

Шаблон скрипта — [`scripts/apps-script/Code.gs`](scripts/apps-script/Code.gs).

Возможности (меню «Траты»):

- **Инициализировать листы** — создаёт «Транзакции», «Бюджеты» и «Отчёт»
  с заголовками, примером данных и условным форматированием;
- **Импортировать транзакции** — отправляет новые строки (со статусом,
  отличным от «отправлено») на `POST /api/transactions/bulk` и отмечает
  результат по каждой строке;
- **Сохранить бюджеты** — UPSERT бюджетов из листа «Бюджеты»;
- **Загрузить отчёт** — пишет траты, лимиты, **процент выполнения бюджета**
  и флаг превышения, подсвечивая превышения красным;
- **Экспортировать транзакции в CSV**.

### Настройка

1. Создайте таблицу → Расширения → Apps Script → вставьте `Code.gs`.
2. В «Настройках проекта» задайте скрипт-свойства:
   - `API_BASE_URL` — `https://go-course.shanaurin.ru` (обязательно HTTPS:
     Google Apps Script не принимает самоподписанные сертификаты);
   - `API_USER`, `API_PASSWORD` — учётные данные (`AUTH_USER`/`AUTH_PASSWORD`).
3. Перезагрузите таблицу — появится меню «Траты» → «Инициализировать листы».

JWT-токен кэшируется в свойствах скрипта на 50 минут и обновляется
автоматически при 401.

---

## Тесты

```bash
go build ./...
go vet ./...
go test ./...
gofmt -l .          # должно быть пусто
```

Тесты не требуют Docker: unit-тесты работают на in-memory хранилище, а
сквозной тест Gateway (`TestEndToEnd`) поднимает Ledger на реальном TCP-порту.
Конкурентный bulk-импорт покрыт отдельными тестами: корректность результата,
сохранение бизнес-правила лимита при параллельной записи, отмена через
`context.Context` и параллельный запуск нескольких пачек (проверяется под `-race`).

### Покрытие тестами

```bash
# bash / Git Bash
./scripts/coverage.sh          # обычный прогон
./scripts/coverage.sh --race   # с детектором гонок

# PowerShell
.\scripts\coverage.ps1
.\scripts\coverage.ps1 -Race
```

Скрипт создаёт в корне репозитория:

- `cover.out` — профиль покрытия (стандартный формат Go);
- `coverage.html` — HTML-отчёт с построчной разметкой.

Покрытие считается по прикладным пакетам (`services/*/internal/...`):
сгенерированный protobuf-код и `main`-функции без тестов только занижали бы
общий процент, поэтому в `-coverpkg` они не входят.

Значения в этом репозитории:

| Прогон | Покрытие |
|---|---|
| `coverage.ps1` / `coverage.sh` (unit-тесты, без внешних сервисов) | **66.2%** |
| то же + интеграционные тесты PostgreSQL и Redis | **80.6%** |

Интеграционные тесты включаются переменными окружения и иначе пропускаются:

```bash
# PostgreSQL (нужна применённая схема: go run ./tools/migrate up)
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/s7ledger?sslmode=disable"
go test ./services/ledger/internal/repository/postgres/...

# Redis
export REDIS_ADDR="localhost:6379"
go test ./services/ledger/internal/cache/redis/...
```

Самый простой способ прогнать всё вместе — поднять Postgres и Redis из compose:

```bash
docker compose up -d postgres redis

export DATABASE_URL="postgres://postgres:postgres@localhost:5432/s7ledger?sslmode=disable"
export GOOSE_DRIVER=postgres
export GOOSE_DBSTRING="$DATABASE_URL"
export GOOSE_MIGRATION_DIR=services/ledger/migrations
go run ./tools/migrate up

export REDIS_ADDR="localhost:6379"
go test -count=1 ./services/ledger/internal/repository/postgres/... ./services/ledger/internal/cache/redis/...
```

Проверка гонок (требуется C-компилятор, т.к. `-race` использует cgo).
В этом окружении GCC находится в `C:\mingw64\bin`:

```bash
# PowerShell
$env:PATH = "C:\mingw64\bin;" + $env:PATH
$env:CGO_ENABLED = "1"
go test -race ./...

# bash / Git Bash
export PATH="/c/mingw64/bin:$PATH"
CGO_ENABLED=1 go test -race ./...
```

> Если `gcc` уже есть в `PATH`, достаточно `CGO_ENABLED=1 go test -race ./...`.

### Что именно проверяют тесты

| Пакет | Тесты |
|---|---|
| `ledger/internal/domain` | валидация транзакций и бюджетов, нормализация категорий, парсинг дат, `BudgetUsagePercent` |
| `ledger/internal/usecase` | бизнес-правило лимита, отчёты с бюджетами, CSV импорт/экспорт, кэш и его инвалидация, конкурентный bulk |
| `ledger/internal/repository/memory` | соблюдение лимита, агрегация по категориям, `Reset`, сортировка бюджетов |
| `ledger/internal/repository/postgres` | тот же контракт на реальном PostgreSQL (интеграционный, через `DATABASE_URL`) |
| `ledger/internal/cache/redis` | TTL, попадания и инвалидация кэша (интеграционный, через `REDIS_ADDR`) |
| `ledger/internal/transport/grpc` | RPC-обработчики, маппинг ошибок, индексы bulk-импорта |
| `gateway/internal/auth` | выдача/проверка JWT, срок действия, чтение конфигурации из окружения |
| `gateway/internal/transport/http` | хендлеры, JWT-middleware, коды ошибок, `TestEndToEnd` по реальному TCP |

