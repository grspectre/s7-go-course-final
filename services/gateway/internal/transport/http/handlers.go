package http

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	ledgerv1 "s7-go-course-final/gen/ledger/v1"
	"s7-go-course-final/services/gateway/internal/auth"
	grpcclient "s7-go-course-final/services/gateway/internal/client/grpc"
)

// knownRoutes сопоставляет путь и список допустимых HTTP-методов для выдачи
// корректного 405 Method Not Allowed в едином JSON-формате.
var knownRoutes = map[string]string{
	"/ping":                    http.MethodGet,
	"/api/auth/login":          http.MethodPost,
	"/api/transactions":        http.MethodGet + ", " + http.MethodPost,
	"/api/transactions/bulk":   http.MethodPost,
	"/api/budgets":             http.MethodGet + ", " + http.MethodPost,
	"/api/reports/summary":     http.MethodGet,
	"/api/transactions/import": http.MethodPost,
	"/api/transactions/export": http.MethodGet,
}

// API — HTTP-обработчики Gateway поверх gRPC-клиента Ledger.
type API struct {
	ledger *grpcclient.Client
	auth   *auth.Manager
}

// New создаёт HTTP-слой поверх клиента Ledger и менеджера JWT.
func New(ledger *grpcclient.Client, manager *auth.Manager) *API {
	return &API{ledger: ledger, auth: manager}
}

// Handler регистрирует публичные и защищённые маршруты.
//
// Публичные: GET /ping, POST /api/auth/login.
// Защищённые (JWT): /api/budgets, /api/transactions, /api/reports/*.
func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	requireAuth := func(h http.HandlerFunc) http.Handler {
		return JWTAuth(a.auth)(h)
	}

	// Публичные маршруты.
	mux.HandleFunc("GET /ping", a.ping)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("GET /openapi.yaml", a.openapiHandler)
	mux.HandleFunc("GET /swagger", a.swaggerUIHandler)
	mux.HandleFunc("GET /swagger/", a.swaggerUIHandler)

	// Защищённые маршруты (JWT).
	mux.Handle("POST /api/transactions", requireAuth(a.createTransaction))
	mux.Handle("POST /api/transactions/bulk", requireAuth(a.bulkTransactions))
	mux.Handle("GET /api/transactions", requireAuth(a.listTransactions))
	mux.Handle("POST /api/budgets", requireAuth(a.createBudget))
	mux.Handle("GET /api/budgets", requireAuth(a.listBudgets))
	mux.Handle("GET /api/reports/summary", requireAuth(a.reportSummary))
	mux.Handle("POST /api/transactions/import", requireAuth(a.importTransactions))
	mux.Handle("GET /api/transactions/export", requireAuth(a.exportTransactions))

	// Единый JSON-формат ошибок для неизвестных путей и методов.
	mux.HandleFunc("/", a.notFound)

	return Chain(mux, ContentTypeJSON, Logging)
}

// ping обрабатывает GET /ping (публичный, без авторизации).
func (a *API) ping(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, PingResponse{Status: "ok"})
}

// login обрабатывает POST /api/auth/login и выдаёт JWT.
func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}

	if !a.auth.Authenticate(req.Username, req.Password) {
		writeError(w, http.StatusUnauthorized, errUnauthorized)
		return
	}

	token, err := a.auth.IssueToken(req.Username)
	if err != nil {
		log.Printf("login failed: %v", err)
		writeError(w, http.StatusInternalServerError, errInternal)
		return
	}
	writeJSON(w, http.StatusOK, LoginResponse{Token: token})
}

// createTransaction обрабатывает POST /api/transactions.
func (a *API) createTransaction(w http.ResponseWriter, r *http.Request) {
	var req CreateTransactionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}

	saved, err := a.ledger.AddTransaction(r.Context(), req.ToProto())
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, newTransactionResponse(saved))
}

// listTransactions обрабатывает GET /api/transactions.
func (a *API) listTransactions(w http.ResponseWriter, r *http.Request) {
	txs, err := a.ledger.ListTransactions(r.Context())
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, newTransactionResponses(txs))
}

// createBudget обрабатывает POST /api/budgets.
func (a *API) createBudget(w http.ResponseWriter, r *http.Request) {
	var req CreateBudgetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}

	saved, err := a.ledger.SetBudget(r.Context(), req.ToProto())
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, newBudgetResponse(saved))
}

// listBudgets обрабатывает GET /api/budgets.
func (a *API) listBudgets(w http.ResponseWriter, r *http.Request) {
	budgets, err := a.ledger.ListBudgets(r.Context())
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, newBudgetResponses(budgets))
}

// reportSummary обрабатывает GET /api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD.
func (a *API) reportSummary(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseDateRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	summary, err := a.ledger.GetReportSummary(r.Context(), from, to)
	if err != nil {
		writeGRPCError(w, err)
		return
	}

	items := make([]ReportCategoryResponse, 0, len(summary.GetByCategory()))
	for _, item := range summary.GetByCategory() {
		items = append(items, ReportCategoryResponse{
			Category:           item.GetCategory(),
			Total:              item.GetTotal(),
			Limit:              item.GetLimit(),
			BudgetUsagePercent: item.GetBudgetUsagePercent(),
			OverBudget:         item.GetOverBudget(),
		})
	}
	writeJSON(w, http.StatusOK, ReportSummaryResponse{
		From:               summary.GetFrom(),
		To:                 summary.GetTo(),
		Total:              summary.GetTotal(),
		TotalLimit:         summary.GetTotalLimit(),
		BudgetUsagePercent: summary.GetBudgetUsagePercent(),
		ByCategory:         items,
	})
}

// bulkTransactions обрабатывает POST /api/transactions/bulk.
//
// Транзакции пишутся конкурентно пулом воркеров в Ledger; число воркеров
// задаётся полем workers (по умолчанию 4). Отмена HTTP-запроса клиентом
// пробрасывается в контекст и останавливает обработку.
func (a *API) bulkTransactions(w http.ResponseWriter, r *http.Request) {
	var req BulkTransactionsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if len(req.Transactions) == 0 {
		writeError(w, http.StatusBadRequest, "требуется непустой массив transactions")
		return
	}

	inputs := make([]*ledgerv1.TransactionInput, 0, len(req.Transactions))
	for _, item := range req.Transactions {
		inputs = append(inputs, item.ToProto())
	}

	result, err := a.ledger.BulkAddTransactions(r.Context(), inputs, req.Workers)
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, newImportResponse(result))
}

// importTransactions обрабатывает POST /api/transactions/import.
//
// Поддерживает два варианта тела:
//   - {"csv": "date,category,amount,description\n..."} — импорт CSV;
//   - {"transactions":[{...}, ...]} — импорт массива JSON.
func (a *API) importTransactions(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		CSV          string                     `json:"csv"`
		Transactions []CreateTransactionRequest `json:"transactions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}

	var (
		result *ledgerv1.ImportTransactionsResponse
		err    error
	)
	if strings.TrimSpace(payload.CSV) != "" {
		result, err = a.ledger.ImportTransactionsCSV(r.Context(), []byte(payload.CSV))
	} else if len(payload.Transactions) > 0 {
		inputs := make([]*ledgerv1.TransactionInput, 0, len(payload.Transactions))
		for _, item := range payload.Transactions {
			inputs = append(inputs, item.ToProto())
		}
		result, err = a.ledger.ImportTransactions(r.Context(), inputs)
	} else {
		writeError(w, http.StatusBadRequest, "требуется поле csv или transactions")
		return
	}

	if err != nil {
		writeGRPCError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, newImportResponse(result))
}

// exportTransactions обрабатывает GET /api/transactions/export и отдаёт CSV.
func (a *API) exportTransactions(w http.ResponseWriter, r *http.Request) {
	data, err := a.ledger.ExportTransactionsCSV(r.Context())
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	writeRaw(w, http.StatusOK, "text/csv; charset=utf-8", data)
}

// notFound обслуживает неизвестные маршруты: 405 для известного пути
// с неподдерживаемым методом и 404 для всех остальных случаев.
func (a *API) notFound(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	if allowed, ok := knownRoutes[path]; ok {
		w.Header().Set("Allow", allowed)
		writeError(w, http.StatusMethodNotAllowed, errMethodNotAllowed)
		return
	}
	writeError(w, http.StatusNotFound, errNotFound)
}

// parseDateRange разбирает параметры from/to в формате YYYY-MM-DD.
func parseDateRange(r *http.Request) (string, string, error) {
	fromRaw := strings.TrimSpace(r.URL.Query().Get("from"))
	toRaw := strings.TrimSpace(r.URL.Query().Get("to"))

	if fromRaw == "" || toRaw == "" {
		return "", "", fmt.Errorf("параметры from и to обязательны (формат YYYY-MM-DD)")
	}

	from, err := time.Parse(time.DateOnly, fromRaw)
	if err != nil {
		return "", "", fmt.Errorf("некорректный параметр from: %q", fromRaw)
	}
	to, err := time.Parse(time.DateOnly, toRaw)
	if err != nil {
		return "", "", fmt.Errorf("некорректный параметр to: %q", toRaw)
	}
	if to.Before(from) {
		return "", "", fmt.Errorf("некорректный интервал: from позже to")
	}
	return from.Format(time.DateOnly), to.Format(time.DateOnly), nil
}

// newImportResponse конвертирует результат импорта в DTO ответа.
func newImportResponse(result *ledgerv1.ImportTransactionsResponse) ImportResponse {
	imported := newTransactionResponses(result.GetImported())
	errs := make([]ImportErrorResponse, 0, len(result.GetErrors()))
	for _, item := range result.GetErrors() {
		errs = append(errs, ImportErrorResponse{Index: int(item.GetIndex()), Message: item.GetMessage()})
	}
	return ImportResponse{
		Imported:      imported,
		Errors:        errs,
		ImportedCount: int(result.GetImportedCount()),
		FailedCount:   int(result.GetFailedCount()),
	}
}
