package usecase_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"s7-go-course-final/services/ledger/internal/domain"
	"s7-go-course-final/services/ledger/internal/repository/memory"
	"s7-go-course-final/services/ledger/internal/usecase"
)

// newService создаёт сервис на in-memory хранилище без кэша.
func newService() *usecase.Service {
	return usecase.New(memory.New(), nil)
}

func TestSetBudget(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newService()

	if _, err := svc.SetBudget(ctx, domain.Budget{Category: "Еда", Limit: 1000.0}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}

	b, exists := svc.GetBudget(ctx, "  еДа ")
	if !exists {
		t.Fatalf("ожидалось наличие бюджета 'Еда'")
	}
	if b.Category != "еда" || b.Limit != 1000.0 {
		t.Errorf("неожиданный бюджет: %+v", b)
	}

	if _, err := svc.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 2500.0}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}
	b, _ = svc.GetBudget(ctx, "еда")
	if b.Limit != 2500.0 {
		t.Errorf("ожидался обновлённый лимит 2500, получено %v", b.Limit)
	}

	if _, err := svc.SetBudget(ctx, domain.Budget{Category: "   ", Limit: 500.0}); !errors.Is(err, domain.ErrEmptyCategory) {
		t.Errorf("ожидалась ErrEmptyCategory, получено %v", err)
	}
}

func TestAddTransaction(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newService()

	saved, err := svc.AddTransaction(ctx, domain.Transaction{Amount: 500, Category: "Еда", Description: "Обед"})
	if err != nil {
		t.Fatalf("AddTransaction() error = %v", err)
	}
	if saved.ID != 1 {
		t.Errorf("ID = %d, ожидался 1", saved.ID)
	}
	if saved.Category != "еда" {
		t.Errorf("категория = %q, ожидалась 'еда'", saved.Category)
	}
	if saved.Date.IsZero() {
		t.Error("дата должна быть проставлена автоматически")
	}

	if _, err := svc.AddTransaction(ctx, domain.Transaction{Amount: 0, Category: "еда"}); !errors.Is(err, domain.ErrInvalidAmount) {
		t.Errorf("ожидалась ErrInvalidAmount, получено %v", err)
	}
	if _, err := svc.AddTransaction(ctx, domain.Transaction{Amount: 100, Category: "   "}); !errors.Is(err, domain.ErrEmptyCategory) {
		t.Errorf("ожидалась ErrEmptyCategory, получено %v", err)
	}
}

func TestBudgetExceededBusinessRule(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newService()

	if _, err := svc.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 5000}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}
	if _, err := svc.AddTransaction(ctx, domain.Transaction{Amount: 3000, Category: "еда"}); err != nil {
		t.Fatalf("транзакция в пределах лимита отклонена: %v", err)
	}

	_, err := svc.AddTransaction(ctx, domain.Transaction{Amount: 2500, Category: "еда"})
	if !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("ожидалась ErrBudgetExceeded, получено %v", err)
	}

	txs, _ := svc.ListTransactions(ctx)
	if len(txs) != 1 {
		t.Errorf("отклонённая транзакция не должна сохраняться: %d", len(txs))
	}

	// Ровно на границе лимита добавление разрешено.
	if _, err := svc.AddTransaction(ctx, domain.Transaction{Amount: 2000, Category: "ЕДА"}); err != nil {
		t.Errorf("транзакция ровно на границе лимита отклонена: %v", err)
	}
}

func TestListEmptySlices(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newService()

	txs, err := svc.ListTransactions(ctx)
	if err != nil {
		t.Fatalf("ListTransactions() error = %v", err)
	}
	if txs == nil || len(txs) != 0 {
		t.Errorf("ожидался не-nil пустой срез транзакций, получено %#v", txs)
	}

	budgets, err := svc.ListBudgets(ctx)
	if err != nil {
		t.Fatalf("ListBudgets() error = %v", err)
	}
	if budgets == nil || len(budgets) != 0 {
		t.Errorf("ожидался не-nil пустой срез бюджетов, получено %#v", budgets)
	}
}

func TestGetReportSummary(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newService()

	mustAdd := func(tx domain.Transaction) {
		t.Helper()
		if _, err := svc.AddTransaction(ctx, tx); err != nil {
			t.Fatalf("AddTransaction() error = %v", err)
		}
	}
	mustAdd(domain.Transaction{Amount: 100, Category: "еда", Date: time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)})
	mustAdd(domain.Transaction{Amount: 250, Category: "Еда", Date: time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)})
	mustAdd(domain.Transaction{Amount: 300, Category: "транспорт", Date: time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)})
	mustAdd(domain.Transaction{Amount: 999, Category: "еда", Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)})

	summary, err := svc.GetReportSummary(ctx,
		time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("GetReportSummary() error = %v", err)
	}

	if summary.From != "2026-05-01" || summary.To != "2026-05-31" {
		t.Errorf("неверные границы: %+v", summary)
	}
	if len(summary.ByCategory) != 2 {
		t.Fatalf("ожидалось 2 категории, получено %d", len(summary.ByCategory))
	}
	if summary.ByCategory[0].Category != "еда" || summary.ByCategory[0].Total != 350 {
		t.Errorf("неверная агрегация по 'еда': %+v", summary.ByCategory[0])
	}
	if summary.Total != 650 {
		t.Errorf("неверная общая сумма: %v", summary.Total)
	}

	if _, err := svc.GetReportSummary(ctx,
		time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)); !errors.Is(err, domain.ErrInvalidDateRange) {
		t.Errorf("ожидалась ErrInvalidDateRange, получено %v", err)
	}
}

func TestImportTransactions(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newService()

	result, err := svc.ImportTransactions(ctx, []domain.Transaction{
		{Amount: 100, Category: "еда", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)},
		{Amount: -1, Category: "еда"},
		{Amount: 200, Category: "транспорт"},
	})
	if err != nil {
		t.Fatalf("ImportTransactions() error = %v", err)
	}
	if len(result.Imported) != 2 {
		t.Errorf("импортировано %d, ожидалось 2", len(result.Imported))
	}
	if len(result.Errors) != 1 || result.Errors[0].Index != 2 {
		t.Errorf("ожидалась одна ошибка по индексу 2, получено %+v", result.Errors)
	}
}

func TestCSVImportExport(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newService()

	if _, err := svc.AddTransaction(ctx, domain.Transaction{Amount: 150.5, Category: "еда", Description: "Обед", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatalf("AddTransaction() error = %v", err)
	}

	data, err := svc.ExportTransactionsCSV(ctx)
	if err != nil {
		t.Fatalf("ExportTransactionsCSV() error = %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "date,category,amount,description") {
		t.Errorf("ожидался заголовок CSV, получено: %s", content)
	}
	if !strings.Contains(content, "2026-05-01,еда,150.50,Обед") {
		t.Errorf("ожидалась строка транзакции, получено: %s", content)
	}

	svc2 := newService()
	csvData := "date,category,amount,description\n2026-05-01,еда,100,Обед\n2026-05-02,транспорт,abc,Такси\n2026-05-03,книги,200,Книга\n"
	result, err := svc2.ImportTransactionsCSV(ctx, []byte(csvData))
	if err != nil {
		t.Fatalf("ImportTransactionsCSV() error = %v", err)
	}
	if len(result.Imported) != 2 {
		t.Errorf("импортировано %d, ожидалось 2", len(result.Imported))
	}
	if len(result.Errors) != 1 || result.Errors[0].Index != 2 {
		t.Errorf("ожидалась ошибка по строке 2, получено %+v", result.Errors)
	}
}
