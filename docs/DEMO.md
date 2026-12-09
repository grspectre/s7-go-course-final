# Сценарий демонстрации проекта

Документ описывает, что и в каком порядке показывать на защите, и какие
артефакты приложить к сдаче. Все команды приведены для подготовленного
окружения (см. `AGENTS.md`).

---

## 0. Что приложить к сдаче

| Артефакт | Где взять |
|---|---|
| Ссылка на репозиторий | GitHub |
| Работающий стенд | `https://go-course.shanaurin.ru/ping` |
| Swagger UI | `https://go-course.shanaurin.ru/swagger/` |
| OpenAPI-спецификация | `services/gateway/api/openapi.yaml` (или `https://go-course.shanaurin.ru/openapi.yaml`) |
| Google Таблица (шаблон для копирования) | [Google Таблица](https://docs.google.com/spreadsheets/d/11vz3qYHCad-eiLzS6PopwiGav9C81zfUdTkP0Xf-OZM/edit?usp=sharing) (скрипт в [`scripts/apps-script/Code.gs`](../scripts/apps-script/Code.gs)) |
| `cover.out` и `coverage.html` | `./scripts/coverage.ps1` |
| Демонстрация UI (видео) | [Яндекс.Диск](https://disk.yandex.ru/i/Ct3e8riY-4-64Q) |

---

## 1. Проверка запуска и тестов (5 баллов — репозиторий и запуск)

```powershell
# Стандартные проверки без Docker
go build ./...
go vet ./...
go test ./...
gofmt -l .          # пусто

# С детектором гонок (GCC подключается скриптом автоматически)
$env:PATH = "C:\mingw64\bin;" + $env:PATH
$env:CGO_ENABLED = "1"
go test -race ./...
```

Ожидаемый результат: все пакеты `ok`, гонок нет, `gofmt -l .` пуст.

### Покрытие

```powershell
.\scripts\coverage.ps1
```

Показываем `cover.out`, открываем `coverage.html` в браузере.

---

## 2. Запуск стека и базовое API (5+5 баллов)

```bash
cp .env.example .env      # выставить GATEWAY_BIND=0.0.0.0 для локальной проверки
docker compose up --build -d
docker compose ps
```

```bash
# Публичный эндпоинт
curl http://localhost:8080/ping

# JWT
TOKEN=$(curl -s -X POST http://localhost:8080/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin"}' | jq -r .token)

# Бюджет
curl -X POST http://localhost:8080/api/budgets \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"category":"еда","limit":5000}'

# Транзакция в пределах лимита -> 201
curl -X POST http://localhost:8080/api/transactions \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"amount":1500.5,"category":"еда","description":"Супермаркет","date":"2026-05-01"}'

# Показать проверку статусов:
curl -i http://localhost:8080/api/budgets                     # 401
curl -i -X POST http://localhost:8080/api/budgets \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"category":"еда","limit":0}'                            # 400
curl -i http://localhost:8080/api/unknown                      # 404
curl -i -X PUT http://localhost:8080/api/budgets \
  -H "Authorization: Bearer $TOKEN"                            # 405
```

Показать единый формат ошибки `{"error": "..."}`.

---

## 3. Бизнес-правило и отчёт (5+5 баллов)

```bash
# Превышение лимита -> 409 budget exceeded
curl -i -X POST http://localhost:8080/api/transactions \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"amount":4000,"category":"еда","description":"Банкет","date":"2026-05-02"}'

# Отчёт с процентом выполнения бюджета
curl "http://localhost:8080/api/reports/summary?from=2026-05-01&to=2026-05-31" \
  -H "Authorization: Bearer $TOKEN" | jq
```

Ключевые поля ответа: `total`, `total_limit`, `budget_usage_percent`,
`by_category[].limit`, `by_category[].budget_usage_percent`,
`by_category[].over_budget`.

---

## 4. Кэш Redis (5 баллов)

```bash
docker compose logs -f ledger
```

Дважды подряд запрашиваем один и тот же отчёт: в логах видно
`cache miss -> set: report:summary:...`, затем `cache hit: report:summary:...`.

Добавляем транзакцию и снова запрашиваем отчёт — снова `cache miss -> set`
(кэш инвалидирован).

---

## 5. PostgreSQL и миграции (5 баллов)

```bash
docker compose exec postgres psql -U postgres -d s7ledger -c '\dt'
docker compose exec postgres psql -U postgres -d s7ledger \
  -c 'SELECT category, limit_amount FROM budgets;'
docker compose exec postgres psql -U postgres -d s7ledger \
  -c 'SELECT * FROM goose_db_version;'
```

---

## 6. gRPC-разделение (5 баллов)

Показываем `proto/ledger/v1/ledger.proto` и структуру каталогов: Gateway не
имеет доступа к БД, все операции идут через `LedgerClient`. Показать
маппинг ошибок в `services/ledger/internal/transport/grpc/server.go`
(`MapError`) и в `services/gateway/internal/transport/http/errors.go`.

---

## 7. JWT-авторизация (5 баллов)

- `POST /api/auth/login` возвращает токен;
- без `Authorization` любой `/api/*` отдаёт 401;
- с испорченным токеном — 401;
- в логах Gateway видно, что запрос дошёл до обработчика только после
  проверки middleware.

---

## 8. Конкурентный bulk-импорт (5 баллов)

```bash
curl -X POST http://localhost:8080/api/transactions/bulk \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{
        "workers": 8,
        "transactions": [
          {"amount":100,"category":"еда","date":"2026-05-03"},
          {"amount":200,"category":"транспорт","date":"2026-05-03"},
          {"amount":0,"category":"еда"},
          {"amount":300,"category":"книги","date":"2026-05-04"}
        ]
      }' | jq
```

Обратить внимание: `imported_count = 3`, `failed_count = 1`,
`errors[0].index = 3` — индекс соответствует исходному порядку.

Показать `services/ledger/internal/usecase/bulk.go`: пул воркеров на каналах
(`jobs`, `results`), `sync.WaitGroup`, проверку `ctx.Err()` и сбор результатов
по индексу. Показать тест `TestBulkAddTransactionsConcurrentSafety`, который
проходит под `-race`.

---

## 9. Развёртывание через Ansible (часть критерия «запуск»)

```bash
cd deploy/ansible
cp hosts.ini.example hosts.ini        # IP сервера
$EDITOR group_vars/all.yml            # domain, letsencrypt_email, секреты
ansible-galaxy collection install -r requirements.yml
ansible-playbook -i hosts.ini playbook.yml
```

Итог: `https://go-course.shanaurin.ru/ping` отвечает `{"status":"ok"}`.
Показать `deploy/ansible/roles/nginx/templates/https.conf.j2` (reverse proxy
на `127.0.0.1:8080`) и что порты 5432/6379 наружу не смотрят.

---

## 10. Google Таблицы (5 баллов)

Скрипт: `scripts/apps-script/Code.gs`.

### Подготовка

1. Создать Google Таблицу, назвать её.
2. Расширения → Apps Script → вставить `Code.gs`.
3. Настройки проекта → Свойства скрипта:
   - `API_BASE_URL` = `https://go-course.shanaurin.ru`
   - `API_USER` = `admin`
   - `API_PASSWORD` = пароль из `.env`.
4. Перезагрузить таблицу.

### Демонстрация

| Шаг | Действие | Что показать |
|---|---|---|
| 1 | Меню «Траты» → **Инициализировать листы** | появились листы «Транзакции», «Бюджеты», «Отчёт» |
| 2 | Лист «Бюджеты»: `еда / 20000`, `транспорт / 5000` → **Сохранить бюджеты** | «Сохранено бюджетов: 2» |
| 3 | Лист «Транзакции»: добавить 2–3 строки → **Импортировать транзакции** | колонка «Статус» = `отправлено` |
| 4 | Лист «Отчёт»: период текущего месяца → **Загрузить отчёт** | траты, лимиты, **процент бюджета**, превышения подсвечены красным |
| 5 | Добавить трату сверх лимита → **Импортировать** | строка помечена `ошибка`, во всплывающем окне `budget exceeded` |
| 6 | **Экспортировать транзакции в CSV** | появился лист «Экспорт» |

### Ссылка на таблицу

Перед сдачей выдать доступ «Читатель» по ссылке и приложить её к работе.
Скрипт и свойства при копировании таблицы не переносятся — это нормально,
в инструкции описано, как настроить заново.

---

## 11. Резюме соответствия критериям

| № | Критерий | Где подтверждается |
|---|---|---|
| 1 | Репозиторий и запуск | `README.md`, `docker compose`, Ansible |
| 2 | Базовое API | `handlers.go`, `handlers_test.go` |
| 3 | PostgreSQL и миграции | `repository/postgres`, `migrations/`, `tools/migrate` |
| 4 | Бизнес-правило, отчёт, CSV | `usecase/service.go`, `usecase/csv.go` |
| 5 | Тестирование | `*_test.go`, `scripts/coverage.*`, `-race` |
| 6 | Redis-кэш | `cache/redis`, `cache_test.go` |
| 7 | gRPC | `proto/`, `transport/grpc`, `client/grpc` |
| 8 | JWT-авторизация | `internal/auth`, `middleware.go` |
| 9 | Google Таблицы | `scripts/apps-script/Code.gs` |
| 10 | CSV / конкурентный bulk | `usecase/bulk.go`, `POST /api/transactions/bulk` |
