// Package http реализует HTTP-слой Gateway: DTO запросов и ответов,
// middleware (JWT, логирование, Content-Type), обработчики и маппинг
// gRPC status codes в HTTP-коды.
package http

import (
	"fmt"
	"strings"
	"time"

	ledgerv1 "s7-go-course-final/gen/ledger/v1"
)

// TransactionDate — дата транзакции во входящем запросе.
//
// Принимает как полный RFC3339 ("2026-10-09T12:30:00Z"), так и дату без
// времени ("2026-05-01"). Пустое значение оставляет дату нулевой — тогда
// бизнес-логика подставляет текущую дату.
type TransactionDate struct {
	time.Time
}

// UnmarshalJSON реализует гибкий разбор даты из JSON-строки.
func (d *TransactionDate) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "" || raw == "null" {
		d.Time = time.Time{}
		return nil
	}

	value := strings.Trim(raw, `"`)
	for _, layout := range []string{time.RFC3339, time.DateOnly} {
		if parsed, err := time.Parse(layout, value); err == nil {
			d.Time = parsed
			return nil
		}
	}
	return fmt.Errorf("некорректная дата транзакции: %q", value)
}

// CreateTransactionRequest — DTO создания транзакции.
type CreateTransactionRequest struct {
	Amount      float64         `json:"amount"`
	Category    string          `json:"category"`
	Description string          `json:"description"`
	Date        TransactionDate `json:"date"`
}

// TransactionResponse — DTO транзакции, отдаваемой наружу.
type TransactionResponse struct {
	ID          int64     `json:"id"`
	Amount      float64   `json:"amount"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	Date        time.Time `json:"date"`
}

// CreateBudgetRequest — DTO создания (обновления) бюджета.
type CreateBudgetRequest struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Period   string  `json:"period,omitempty"`
}

// BudgetResponse — DTO бюджета, отдаваемого наружу.
type BudgetResponse struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Period   string  `json:"period,omitempty"`
}

// ReportCategoryResponse — суммарные расходы по категории и выполнение бюджета.
type ReportCategoryResponse struct {
	Category string  `json:"category"`
	Total    float64 `json:"total"`
	// Limit — лимит бюджета по категории (0 — бюджет не задан).
	Limit float64 `json:"limit"`
	// BudgetUsagePercent — процент выполнения бюджета (total / limit * 100).
	BudgetUsagePercent float64 `json:"budget_usage_percent"`
	// OverBudget — true, если расходы превысили лимит.
	OverBudget bool `json:"over_budget"`
}

// ReportSummaryResponse — DTO сводного отчёта за интервал.
type ReportSummaryResponse struct {
	From       string  `json:"from"`
	To         string  `json:"to"`
	Total      float64 `json:"total"`
	TotalLimit float64 `json:"total_limit"`
	// BudgetUsagePercent — процент выполнения общего лимита бюджета.
	BudgetUsagePercent float64                  `json:"budget_usage_percent"`
	ByCategory         []ReportCategoryResponse `json:"by_category"`
}

// LoginRequest — DTO входа в систему.
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LoginResponse — DTO успешного входа с JWT.
type LoginResponse struct {
	Token string `json:"token"`
}

// ImportErrorResponse — ошибка обработки одной строки импорта.
type ImportErrorResponse struct {
	Index   int    `json:"index"`
	Message string `json:"message"`
}

// ImportResponse — результат массового импорта транзакций.
type ImportResponse struct {
	Imported      []TransactionResponse `json:"imported"`
	Errors        []ImportErrorResponse `json:"errors"`
	ImportedCount int                   `json:"imported_count"`
	FailedCount   int                   `json:"failed_count"`
}

// ImportCSVRequest — DTO импорта CSV: содержимое файла.
type ImportCSVRequest struct {
	CSV string `json:"csv"`
}

// BulkTransactionsRequest — DTO конкурентного массового добавления транзакций.
//
// Workers ограничивает число одновременных операций (по умолчанию 4, максимум 16).
type BulkTransactionsRequest struct {
	Transactions []CreateTransactionRequest `json:"transactions"`
	Workers      int                        `json:"workers,omitempty"`
}

// errorResponse — единый формат ошибки: {"error": "текст"}.
type errorResponse struct {
	Error string `json:"error"`
}

// PingResponse — ответ проверки доступности.
type PingResponse struct {
	Status string `json:"status"`
}

// ToProto конвертирует DTO запроса в protobuf TransactionInput.
func (r CreateTransactionRequest) ToProto() *ledgerv1.TransactionInput {
	date := ""
	if !r.Date.Time.IsZero() {
		date = r.Date.Time.Format(time.DateOnly)
	}
	return &ledgerv1.TransactionInput{
		Amount:      r.Amount,
		Category:    r.Category,
		Description: r.Description,
		Date:        date,
	}
}

// ToProto конвертирует DTO запроса в protobuf Budget.
func (r CreateBudgetRequest) ToProto() *ledgerv1.Budget {
	return &ledgerv1.Budget{Category: r.Category, Limit: r.Limit, Period: r.Period}
}

// newTransactionResponse конвертирует protobuf-транзакцию в DTO ответа.
func newTransactionResponse(tx *ledgerv1.Transaction) TransactionResponse {
	date, err := time.Parse(time.DateOnly, tx.GetDate())
	if err != nil {
		date = time.Time{}
	}
	return TransactionResponse{
		ID:          tx.GetId(),
		Amount:      tx.GetAmount(),
		Category:    tx.GetCategory(),
		Description: tx.GetDescription(),
		Date:        date,
	}
}

// newTransactionResponses конвертирует список транзакций, всегда возвращая
// не-nil срез (пустой список сериализуется как []).
func newTransactionResponses(txs []*ledgerv1.Transaction) []TransactionResponse {
	result := make([]TransactionResponse, 0, len(txs))
	for _, tx := range txs {
		result = append(result, newTransactionResponse(tx))
	}
	return result
}

// newBudgetResponse конвертирует protobuf-бюджет в DTO ответа.
func newBudgetResponse(b *ledgerv1.Budget) BudgetResponse {
	return BudgetResponse{Category: b.GetCategory(), Limit: b.GetLimit(), Period: b.GetPeriod()}
}

// newBudgetResponses конвертирует список бюджетов (пустой список — []).
func newBudgetResponses(budgets []*ledgerv1.Budget) []BudgetResponse {
	result := make([]BudgetResponse, 0, len(budgets))
	for _, b := range budgets {
		result = append(result, newBudgetResponse(b))
	}
	return result
}
