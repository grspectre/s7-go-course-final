package grpc_test

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	ledgerv1 "s7-go-course-final/gen/ledger/v1"
	"s7-go-course-final/services/ledger/internal/domain"
	grpctransport "s7-go-course-final/services/ledger/internal/transport/grpc"
	"s7-go-course-final/services/ledger/testsupport"
)

// newTestClient поднимает gRPC-сервер Ledger на bufconn и возвращает клиента.
func newTestClient(t *testing.T) ledgerv1.LedgerClient {
	t.Helper()
	return testsupport.NewLedgerClient(t)
}

func TestSetBudgetAndListBudgets(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	client := newTestClient(t)

	resp, err := client.SetBudget(ctx, &ledgerv1.SetBudgetRequest{
		Budget: &ledgerv1.Budget{Category: "Еда", Limit: 5000},
	})
	if err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}
	if resp.GetBudget().GetCategory() != "еда" {
		t.Errorf("категория = %q, ожидалась 'еда'", resp.GetBudget().GetCategory())
	}

	list, err := client.ListBudgets(ctx, &ledgerv1.ListBudgetsRequest{})
	if err != nil {
		t.Fatalf("ListBudgets() error = %v", err)
	}
	if len(list.GetBudgets()) != 1 {
		t.Errorf("ожидался 1 бюджет, получено %d", len(list.GetBudgets()))
	}
}

func TestAddTransactionMapping(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	client := newTestClient(t)

	if _, err := client.SetBudget(ctx, &ledgerv1.SetBudgetRequest{
		Budget: &ledgerv1.Budget{Category: "еда", Limit: 5000},
	}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}

	resp, err := client.AddTransaction(ctx, &ledgerv1.AddTransactionRequest{
		Transaction: &ledgerv1.TransactionInput{
			Amount:      1500.5,
			Category:    "еда",
			Description: "Супермаркет",
			Date:        "2026-05-01",
		},
	})
	if err != nil {
		t.Fatalf("AddTransaction() error = %v", err)
	}
	if resp.GetTransaction().GetAmount() != 1500.5 {
		t.Errorf("amount = %v, ожидалось 1500.5", resp.GetTransaction().GetAmount())
	}
	if resp.GetTransaction().GetDate() != "2026-05-01" {
		t.Errorf("date = %q, ожидалось 2026-05-01", resp.GetTransaction().GetDate())
	}
}

func TestErrorMapping(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	client := newTestClient(t)

	if _, err := client.SetBudget(ctx, &ledgerv1.SetBudgetRequest{
		Budget: &ledgerv1.Budget{Category: "еда", Limit: 1000},
	}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}
	if _, err := client.AddTransaction(ctx, &ledgerv1.AddTransactionRequest{
		Transaction: &ledgerv1.TransactionInput{Amount: 900, Category: "еда"},
	}); err != nil {
		t.Fatalf("AddTransaction() error = %v", err)
	}

	tests := []struct {
		name     string
		call     func() error
		wantCode codes.Code
	}{
		{
			name: "превышение бюджета -> FailedPrecondition",
			call: func() error {
				_, err := client.AddTransaction(ctx, &ledgerv1.AddTransactionRequest{
					Transaction: &ledgerv1.TransactionInput{Amount: 500, Category: "еда"},
				})
				return err
			},
			wantCode: codes.FailedPrecondition,
		},
		{
			name: "невалидная сумма -> InvalidArgument",
			call: func() error {
				_, err := client.AddTransaction(ctx, &ledgerv1.AddTransactionRequest{
					Transaction: &ledgerv1.TransactionInput{Amount: 0, Category: "еда"},
				})
				return err
			},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "пустая категория -> InvalidArgument",
			call: func() error {
				_, err := client.SetBudget(ctx, &ledgerv1.SetBudgetRequest{
					Budget: &ledgerv1.Budget{Category: "  ", Limit: 100},
				})
				return err
			},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "некорректная дата -> InvalidArgument",
			call: func() error {
				_, err := client.AddTransaction(ctx, &ledgerv1.AddTransactionRequest{
					Transaction: &ledgerv1.TransactionInput{Amount: 10, Category: "еда", Date: "1800-01-01"},
				})
				return err
			},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "некорректный интервал отчёта -> InvalidArgument",
			call: func() error {
				_, err := client.GetReportSummary(ctx, &ledgerv1.GetReportSummaryRequest{From: "2026-05-31", To: "2026-05-01"})
				return err
			},
			wantCode: codes.InvalidArgument,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if err == nil {
				t.Fatalf("ожидалась ошибка")
			}
			if got := status.Code(err); got != tt.wantCode {
				t.Errorf("code = %v, ожидался %v (err = %v)", got, tt.wantCode, err)
			}
		})
	}
}

func TestImportAndExportCSV(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	client := newTestClient(t)

	csvData := "date,category,amount,description\n2026-05-01,еда,100,Обед\n2026-05-02,транспорт,200,Такси\n"
	importResp, err := client.ImportTransactionsCSV(ctx, &ledgerv1.ImportTransactionsCSVRequest{Data: []byte(csvData)})
	if err != nil {
		t.Fatalf("ImportTransactionsCSV() error = %v", err)
	}
	if importResp.GetImportedCount() != 2 {
		t.Errorf("imported_count = %d, ожидалось 2", importResp.GetImportedCount())
	}

	exportResp, err := client.ExportTransactionsCSV(ctx, &ledgerv1.ExportTransactionsCSVRequest{})
	if err != nil {
		t.Fatalf("ExportTransactionsCSV() error = %v", err)
	}
	if len(exportResp.GetData()) == 0 {
		t.Error("ожидались данные CSV")
	}
}

func TestGetReportSummary(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	client := newTestClient(t)

	mustAdd := func(tx *ledgerv1.TransactionInput) {
		t.Helper()
		if _, err := client.AddTransaction(ctx, &ledgerv1.AddTransactionRequest{Transaction: tx}); err != nil {
			t.Fatalf("AddTransaction() error = %v", err)
		}
	}
	mustAdd(&ledgerv1.TransactionInput{Amount: 100, Category: "еда", Date: "2026-05-01"})
	mustAdd(&ledgerv1.TransactionInput{Amount: 250, Category: "еда", Date: "2026-05-02"})
	mustAdd(&ledgerv1.TransactionInput{Amount: 300, Category: "транспорт", Date: "2026-05-02"})

	resp, err := client.GetReportSummary(ctx, &ledgerv1.GetReportSummaryRequest{From: "2026-05-01", To: "2026-05-31"})
	if err != nil {
		t.Fatalf("GetReportSummary() error = %v", err)
	}
	if resp.GetTotal() != 650 {
		t.Errorf("total = %v, ожидалось 650", resp.GetTotal())
	}
	if len(resp.GetByCategory()) != 2 {
		t.Errorf("категорий = %d, ожидалось 2", len(resp.GetByCategory()))
	}
}

// TestReportBudgetUsageInProto проверяет, что отчёт через gRPC отдаёт лимиты
// и процент выполнения бюджета.
func TestReportBudgetUsageInProto(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	client := newTestClient(t)

	if _, err := client.SetBudget(ctx, &ledgerv1.SetBudgetRequest{
		Budget: &ledgerv1.Budget{Category: "еда", Limit: 1000},
	}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}
	if _, err := client.AddTransaction(ctx, &ledgerv1.AddTransactionRequest{
		Transaction: &ledgerv1.TransactionInput{Amount: 750, Category: "еда", Date: "2026-05-01"},
	}); err != nil {
		t.Fatalf("AddTransaction() error = %v", err)
	}

	resp, err := client.GetReportSummary(ctx, &ledgerv1.GetReportSummaryRequest{From: "2026-05-01", To: "2026-05-31"})
	if err != nil {
		t.Fatalf("GetReportSummary() error = %v", err)
	}
	if len(resp.GetByCategory()) != 1 {
		t.Fatalf("категорий = %d, ожидалась 1", len(resp.GetByCategory()))
	}

	item := resp.GetByCategory()[0]
	if item.GetLimit() != 1000 {
		t.Errorf("limit = %v, ожидалось 1000", item.GetLimit())
	}
	if item.GetBudgetUsagePercent() != 75 {
		t.Errorf("budget_usage_percent = %v, ожидалось 75", item.GetBudgetUsagePercent())
	}
	if item.GetOverBudget() {
		t.Error("over_budget не должен быть выставлен")
	}
	if resp.GetTotalLimit() != 1000 {
		t.Errorf("total_limit = %v, ожидалось 1000", resp.GetTotalLimit())
	}
	if resp.GetBudgetUsagePercent() != 75 {
		t.Errorf("budget_usage_percent отчёта = %v, ожидалось 75", resp.GetBudgetUsagePercent())
	}
}

// TestBulkAddTransactions проверяет конкурентный RPC: индексы ошибок должны
// соответствовать исходному порядку элементов запроса.
func TestBulkAddTransactions(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	client := newTestClient(t)

	resp, err := client.BulkAddTransactions(ctx, &ledgerv1.BulkAddTransactionsRequest{
		Workers: 4,
		Transactions: []*ledgerv1.TransactionInput{
			{Amount: 100, Category: "еда", Date: "2026-05-01"},
			{Amount: 0, Category: "еда", Date: "2026-05-01"}, // индекс 2 — ошибка
			{Amount: 200, Category: "транспорт", Date: "2026-05-01"},
			{Amount: 50, Category: "еда", Date: "1800-01-01"}, // индекс 4 — ошибка
			{Amount: 300, Category: "еда", Date: "2026-05-02"},
		},
	})
	if err != nil {
		t.Fatalf("BulkAddTransactions() error = %v", err)
	}
	if resp.GetImportedCount() != 3 {
		t.Errorf("imported_count = %d, ожидалось 3", resp.GetImportedCount())
	}
	if resp.GetFailedCount() != 2 {
		t.Errorf("failed_count = %d, ожидалось 2", resp.GetFailedCount())
	}

	indexes := make([]int, 0, len(resp.GetErrors()))
	for _, item := range resp.GetErrors() {
		indexes = append(indexes, int(item.GetIndex()))
	}
	if len(indexes) != 2 || indexes[0] != 2 || indexes[1] != 4 {
		t.Errorf("индексы ошибок = %v, ожидались [2 4]", indexes)
	}
}

// TestMapError проверяет прямое преобразование ошибок в status codes.
func TestMapError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		err      error
		wantCode codes.Code
	}{
		{"nil", nil, codes.OK},
		{"превышение бюджета", domain.NewBudgetExceeded("еда", 100, 100, 1), codes.FailedPrecondition},
		{"пустая категория", domain.ErrEmptyCategory, codes.InvalidArgument},
		{"невалидный интервал", domain.ErrInvalidDateRange, codes.InvalidArgument},
		{"внутренняя ошибка", errors.New("db connection lost"), codes.Internal},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := status.Code(grpctransport.MapError(tt.err)); got != tt.wantCode {
				t.Errorf("code = %v, ожидался %v", got, tt.wantCode)
			}
		})
	}
}
