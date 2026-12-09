package http_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"s7-go-course-final/services/gateway/internal/auth"
	grpcclient "s7-go-course-final/services/gateway/internal/client/grpc"
	httptransport "s7-go-course-final/services/gateway/internal/transport/http"
	"s7-go-course-final/services/ledger/testsupport"
)

// testEnv — тестовое окружение: Ledger за bufconn + HTTP-слой Gateway.
type testEnv struct {
	handler http.Handler
	auth    *auth.Manager
	token   string
}

// newTestEnv поднимает in-process Ledger и Gateway с фиксированным секретом.
func newTestEnv(t *testing.T) *testEnv {
	t.Helper()

	conn := testsupport.NewGRPCConn(t)

	manager := auth.NewManager(auth.Config{
		Secret:   "test-secret",
		User:     "admin",
		Password: "secret",
		TTL:      time.Hour,
	})
	token, err := manager.IssueToken("admin")
	if err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}

	client := grpcclient.NewFromConn(conn)
	return &testEnv{
		handler: httptransport.New(client, manager).Handler(),
		auth:    manager,
		token:   token,
	}
}

// do выполняет запрос с Bearer-токеном (если token != "").
func (e *testEnv) do(t *testing.T, method, target, body, token string) *httptest.ResponseRecorder {
	t.Helper()

	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// decodeError извлекает текст ошибки из JSON-ответа.
func decodeError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("не удалось декодировать тело %q: %v", rec.Body.String(), err)
	}
	return payload.Error
}

func requireContentType(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got, want := rec.Header().Get("Content-Type"), "application/json; charset=utf-8"; got != want {
		t.Errorf("Content-Type = %q, ожидалось %q", got, want)
	}
}

func TestPingAndLogin(t *testing.T) {
	env := newTestEnv(t)

	rec := env.do(t, http.MethodGet, "/ping", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /ping статус = %d, ожидался %d", rec.Code, http.StatusOK)
	}
	requireContentType(t, rec)

	rec = env.do(t, http.MethodPost, "/api/auth/login", `{"username":"admin","password":"secret"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("login статус = %d, ожидался %d (%s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	var login struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil {
		t.Fatalf("не удалось декодировать login: %v", err)
	}
	if login.Token == "" {
		t.Fatal("ожидался JWT-токен")
	}
	if _, err := env.auth.ParseToken(login.Token); err != nil {
		t.Errorf("выданный токен невалиден: %v", err)
	}

	rec = env.do(t, http.MethodPost, "/api/auth/login", `{"username":"admin","password":"wrong"}`, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("неверный пароль: статус = %d, ожидался %d", rec.Code, http.StatusUnauthorized)
	}
	if got := decodeError(t, rec); got != "unauthorized" {
		t.Errorf("текст ошибки = %q, ожидалось 'unauthorized'", got)
	}

	// GET /openapi.yaml
	rec = env.do(t, http.MethodGet, "/openapi.yaml", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /openapi.yaml статус = %d, ожидался %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "openapi: 3.0.3") {
		t.Errorf("ответ /openapi.yaml не содержит версию спецификации")
	}

	// GET /swagger/
	rec = env.do(t, http.MethodGet, "/swagger/", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /swagger/ статус = %d, ожидался %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "SwaggerUIBundle") {
		t.Errorf("ответ /swagger/ не содержит инициализацию Swagger UI")
	}

	// GET /swagger (редирект на /swagger/)
	rec = env.do(t, http.MethodGet, "/swagger", "", "")
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("GET /swagger статус = %d, ожидался %d (redirect)", rec.Code, http.StatusMovedPermanently)
	}

	// GET локальной статики Swagger UI
	rec = env.do(t, http.MethodGet, "/swagger/static/swagger-ui-bundle.js", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /swagger/static/swagger-ui-bundle.js статус = %d, ожидался %d", rec.Code, http.StatusOK)
	}
	if rec.Body.Len() < 100000 {
		t.Errorf("swagger-ui-bundle.js слишком короткий: %d байт", rec.Body.Len())
	}

	rec = env.do(t, http.MethodGet, "/swagger/static/swagger-ui.css", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /swagger/static/swagger-ui.css статус = %d, ожидался %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/css") {
		t.Errorf("Content-Type у swagger-ui.css должен быть text/css, получили: %q", rec.Header().Get("Content-Type"))
	}
}

func TestJWTMiddleware(t *testing.T) {
	env := newTestEnv(t)

	cases := []struct {
		name   string
		target string
		method string
		token  string
		want   int
	}{
		{"без токена", "/api/budgets", http.MethodGet, "", http.StatusUnauthorized},
		{"невалидный токен", "/api/budgets", http.MethodGet, "invalid-token", http.StatusUnauthorized},
		{"валидный токен", "/api/budgets", http.MethodGet, env.token, http.StatusOK},
		{"публичный ping", "/ping", http.MethodGet, "", http.StatusOK},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			rec := env.do(t, tt.method, tt.target, "", tt.token)
			if rec.Code != tt.want {
				t.Fatalf("статус = %d, ожидался %d (%s)", rec.Code, tt.want, rec.Body.String())
			}
			requireContentType(t, rec)
		})
	}
}

func TestBudgets(t *testing.T) {
	env := newTestEnv(t)

	rec := env.do(t, http.MethodPost, "/api/budgets", `{"category":"еда","limit":5000}`, env.token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("статус = %d, ожидался %d (%s)", rec.Code, http.StatusCreated, rec.Body.String())
	}
	requireContentType(t, rec)

	var created httptransport.BudgetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("не удалось декодировать ответ: %v", err)
	}
	if created.Category != "еда" || created.Limit != 5000 {
		t.Errorf("неожиданный ответ: %+v", created)
	}

	listRec := env.do(t, http.MethodGet, "/api/budgets", "", env.token)
	if listRec.Code != http.StatusOK {
		t.Fatalf("статус = %d, ожидался %d", listRec.Code, http.StatusOK)
	}
	var list []httptransport.BudgetResponse
	if err := json.Unmarshal(listRec.Body.Bytes(), &list); err != nil {
		t.Fatalf("не удалось декодировать список: %v", err)
	}
	if len(list) != 1 || list[0].Category != "еда" || list[0].Limit != 5000 {
		t.Errorf("неожиданный список бюджетов: %+v", list)
	}

	// Невалидный лимит -> 400.
	rec = env.do(t, http.MethodPost, "/api/budgets", `{"category":"еда","limit":0}`, env.token)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("статус = %d, ожидался %d", rec.Code, http.StatusBadRequest)
	}
	if got := decodeError(t, rec); !strings.Contains(got, "лимит бюджета должен быть строго больше нуля") {
		t.Errorf("текст ошибки = %q", got)
	}
}

func TestTransactions(t *testing.T) {
	env := newTestEnv(t)

	if rec := env.do(t, http.MethodPost, "/api/budgets", `{"category":"еда","limit":5000}`, env.token); rec.Code != http.StatusCreated {
		t.Fatalf("бюджет не создан: %d (%s)", rec.Code, rec.Body.String())
	}

	rec := env.do(t, http.MethodPost, "/api/transactions",
		`{"amount":1500.5,"category":"еда","description":"Супермаркет","date":"2026-05-01"}`, env.token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("статус = %d, ожидался %d (%s)", rec.Code, http.StatusCreated, rec.Body.String())
	}
	var created httptransport.TransactionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("не удалось декодировать ответ: %v", err)
	}
	if created.ID != 1 || created.Amount != 1500.5 || created.Category != "еда" {
		t.Errorf("неожиданные поля: %+v", created)
	}
	if want := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC); !created.Date.Equal(want) {
		t.Errorf("Date = %v, ожидалось %v", created.Date, want)
	}

	// Превышение бюджета -> 409 Conflict.
	rec = env.do(t, http.MethodPost, "/api/transactions",
		`{"amount":4000,"category":"еда","description":"Банкет"}`, env.token)
	if rec.Code != http.StatusConflict {
		t.Fatalf("статус = %d, ожидался %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}
	if got := decodeError(t, rec); got != "budget exceeded" {
		t.Errorf("текст ошибки = %q, ожидалось 'budget exceeded'", got)
	}

	// Невалидные поля -> 400.
	cases := []string{
		`{"amount":0,"category":"еда"}`,
		`{"amount":100,"category":"   "}`,
		`{"amount":100,"category":"еда","date":"1800-01-01"}`,
	}
	for _, body := range cases {
		rec = env.do(t, http.MethodPost, "/api/transactions", body, env.token)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("тело %s: статус = %d, ожидался %d (%s)", body, rec.Code, http.StatusBadRequest, rec.Body.String())
		}
	}
}

func TestReportsSummary(t *testing.T) {
	env := newTestEnv(t)

	for _, body := range []string{
		`{"amount":100,"category":"еда","description":"Обед","date":"2026-05-01"}`,
		`{"amount":250,"category":"еда","description":"Ужин","date":"2026-05-02"}`,
		`{"amount":300,"category":"транспорт","description":"Такси","date":"2026-05-03"}`,
		`{"amount":900,"category":"еда","description":"Вне интервала","date":"2026-06-01"}`,
	} {
		if rec := env.do(t, http.MethodPost, "/api/transactions", body, env.token); rec.Code != http.StatusCreated {
			t.Fatalf("транзакция не создана: %d (%s)", rec.Code, rec.Body.String())
		}
	}

	rec := env.do(t, http.MethodGet, "/api/reports/summary?from=2026-05-01&to=2026-05-31", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, ожидался %d (%s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	var summary httptransport.ReportSummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("не удалось декодировать отчёт: %v", err)
	}
	if summary.Total != 650 {
		t.Errorf("Total = %v, ожидалось 650", summary.Total)
	}
	if len(summary.ByCategory) != 2 {
		t.Fatalf("категорий = %d, ожидалось 2", len(summary.ByCategory))
	}

	// Некорректные параметры -> 400.
	for _, target := range []string{
		"/api/reports/summary",
		"/api/reports/summary?from=2026-05-01",
		"/api/reports/summary?from=01.05.2026&to=2026-05-31",
		"/api/reports/summary?from=2026-05-31&to=2026-05-01",
	} {
		rec = env.do(t, http.MethodGet, target, "", env.token)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: статус = %d, ожидался %d", target, rec.Code, http.StatusBadRequest)
		}
	}
}

// TestReportBudgetUsage проверяет наличие процента выполнения бюджета в JSON.
func TestReportBudgetUsage(t *testing.T) {
	env := newTestEnv(t)

	if rec := env.do(t, http.MethodPost, "/api/budgets", `{"category":"еда","limit":2000}`, env.token); rec.Code != http.StatusCreated {
		t.Fatalf("бюджет не создан: %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := env.do(t, http.MethodPost, "/api/transactions",
		`{"amount":1500,"category":"еда","date":"2026-05-01"}`, env.token); rec.Code != http.StatusCreated {
		t.Fatalf("транзакция не создана: %d (%s)", rec.Code, rec.Body.String())
	}

	rec := env.do(t, http.MethodGet, "/api/reports/summary?from=2026-05-01&to=2026-05-31", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, ожидался %d (%s)", rec.Code, http.StatusOK, rec.Body.String())
	}

	var summary httptransport.ReportSummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("не удалось декодировать отчёт: %v", err)
	}
	if len(summary.ByCategory) != 1 {
		t.Fatalf("категорий = %d, ожидалась 1", len(summary.ByCategory))
	}
	item := summary.ByCategory[0]
	if item.Limit != 2000 {
		t.Errorf("limit = %v, ожидалось 2000", item.Limit)
	}
	if item.BudgetUsagePercent != 75 {
		t.Errorf("budget_usage_percent = %v, ожидалось 75", item.BudgetUsagePercent)
	}
	if item.OverBudget {
		t.Error("over_budget не должен быть выставлен")
	}
	if summary.TotalLimit != 2000 || summary.BudgetUsagePercent != 75 {
		t.Errorf("итоговые поля бюджета неверны: %+v", summary)
	}
}

// TestBulkTransactions проверяет конкурентный эндпоинт массового добавления.
func TestBulkTransactions(t *testing.T) {
	env := newTestEnv(t)

	body := `{"workers":4,"transactions":[
		{"amount":100,"category":"еда","date":"2026-05-01"},
		{"amount":200,"category":"транспорт","date":"2026-05-01"},
		{"amount":0,"category":"еда"}
	]}`
	rec := env.do(t, http.MethodPost, "/api/transactions/bulk", body, env.token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("статус = %d, ожидался %d (%s)", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var imported httptransport.ImportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &imported); err != nil {
		t.Fatalf("не удалось декодировать ответ: %v", err)
	}
	if imported.ImportedCount != 2 || imported.FailedCount != 1 {
		t.Errorf("imported_count = %d, failed_count = %d; ожидалось 2 и 1",
			imported.ImportedCount, imported.FailedCount)
	}
	if len(imported.Errors) != 1 || imported.Errors[0].Index != 3 {
		t.Errorf("ожидалась одна ошибка по индексу 3: %+v", imported.Errors)
	}

	// Пустой массив -> 400.
	rec = env.do(t, http.MethodPost, "/api/transactions/bulk", `{"transactions":[]}`, env.token)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("пустая пачка: статус = %d, ожидался %d", rec.Code, http.StatusBadRequest)
	}

	// Без токена -> 401.
	rec = env.do(t, http.MethodPost, "/api/transactions/bulk", body, "")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("без токена: статус = %d, ожидался %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestListEmptyArrays(t *testing.T) {
	env := newTestEnv(t)

	for _, target := range []string{"/api/transactions", "/api/budgets"} {
		rec := env.do(t, http.MethodGet, target, "", env.token)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: статус = %d", target, rec.Code)
		}
		if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
			t.Errorf("%s: тело = %q, ожидалось []", target, got)
		}
	}
}

func TestCSVImportExport(t *testing.T) {
	env := newTestEnv(t)

	rec := env.do(t, http.MethodPost, "/api/transactions/import",
		`{"csv":"date,category,amount,description\n2026-05-01,еда,100,Обед\n"}`, env.token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("импорт: статус = %d, ожидался %d (%s)", rec.Code, http.StatusCreated, rec.Body.String())
	}
	var imported httptransport.ImportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &imported); err != nil {
		t.Fatalf("не удалось декодировать импорт: %v", err)
	}
	if imported.ImportedCount != 1 {
		t.Errorf("imported_count = %d, ожидалось 1", imported.ImportedCount)
	}

	rec = env.do(t, http.MethodGet, "/api/transactions/export", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("экспорт: статус = %d, ожидался %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "date,category,amount,description") {
		t.Errorf("ожидался CSV-заголовок, получено: %s", rec.Body.String())
	}
}

func TestMethodNotAllowedAndNotFound(t *testing.T) {
	env := newTestEnv(t)

	rec := env.do(t, http.MethodPut, "/api/budgets", `{}`, env.token)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("статус = %d, ожидался %d", rec.Code, http.StatusMethodNotAllowed)
	}
	if got, want := rec.Header().Get("Allow"), "GET, POST"; got != want {
		t.Errorf("Allow = %q, ожидалось %q", got, want)
	}
	if got := decodeError(t, rec); got != "method not allowed" {
		t.Errorf("текст ошибки = %q", got)
	}

	rec = env.do(t, http.MethodGet, "/api/unknown", "", env.token)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("статус = %d, ожидался %d", rec.Code, http.StatusNotFound)
	}
	if got := decodeError(t, rec); got != "not found" {
		t.Errorf("текст ошибки = %q", got)
	}
}

// TestErrorJSONKeepsCyrillic проверяет, что кириллица в ошибках отдаётся
// «как есть», а не \uXXXX-последовательностями: единый формат ошибки должен
// читаться глазами, в том числе в логах и в Google Apps Script.
func TestErrorJSONKeepsCyrillic(t *testing.T) {
	env := newTestEnv(t)

	rec := env.do(t, http.MethodPost, "/api/budgets", `{"category":"еда","limit":0}`, env.token)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("статус = %d, ожидался %d", rec.Code, http.StatusBadRequest)
	}

	raw := rec.Body.String()
	if strings.Contains(raw, `\u`) {
		t.Fatalf("ответ содержит \\u-последовательности: %s", raw)
	}
	if !strings.Contains(raw, "лимит бюджета должен быть строго больше нуля") {
		t.Errorf("ответ не содержит текст ошибки: %s", raw)
	}
	if got, want := rec.Header().Get("Content-Type"), "application/json; charset=utf-8"; got != want {
		t.Errorf("Content-Type = %q, ожидалось %q", got, want)
	}
}
