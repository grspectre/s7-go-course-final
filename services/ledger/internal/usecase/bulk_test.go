package usecase_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"s7-go-course-final/services/ledger/internal/domain"
	"s7-go-course-final/services/ledger/internal/repository/memory"
	"s7-go-course-final/services/ledger/internal/usecase"
)

// TestReportBudgetUsage проверяет расчёт процента выполнения бюджета
// по категориям и по отчёту в целом.
func TestReportBudgetUsage(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newService()

	mustBudget := func(category string, limit float64) {
		t.Helper()
		if _, err := svc.SetBudget(ctx, domain.Budget{Category: category, Limit: limit}); err != nil {
			t.Fatalf("SetBudget(%q) error = %v", category, err)
		}
	}
	mustAdd := func(amount float64, category string) {
		t.Helper()
		if _, err := svc.AddTransaction(ctx, domain.Transaction{
			Amount:   amount,
			Category: category,
			Date:     time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("AddTransaction(%v, %q) error = %v", amount, category, err)
		}
	}

	// еда: 750 из 1000 -> 75%, транспорт: 500 из 400 -> превышение,
	// развлечения: бюджет задан, но трат нет -> 0%.
	mustBudget("еда", 1000)
	mustBudget("развлечения", 2000)

	mustAdd(500, "еда")
	mustAdd(250, "еда")
	// Лимит транспорта выставляем после траты: бизнес-правило не дало бы
	// добавить 500 при лимите 400, а отчёт должен уметь фиксировать превышение
	// (например, после снижения уже действовавшего лимита).
	mustAdd(500, "транспорт")
	mustBudget("транспорт", 400)

	summary, err := svc.GetReportSummary(ctx,
		time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("GetReportSummary() error = %v", err)
	}

	if len(summary.ByCategory) != 3 {
		t.Fatalf("категорий = %d, ожидалось 3: %+v", len(summary.ByCategory), summary.ByCategory)
	}

	byName := make(map[string]domain.ReportCategory, len(summary.ByCategory))
	for _, item := range summary.ByCategory {
		byName[item.Category] = item
	}

	food, ok := byName["еда"]
	if !ok {
		t.Fatalf("в отчёте нет категории 'еда': %+v", summary.ByCategory)
	}
	if food.Total != 750 || food.Limit != 1000 {
		t.Errorf("еда: total = %v, limit = %v", food.Total, food.Limit)
	}
	if food.BudgetUsagePercent != 75 {
		t.Errorf("еда: budget_usage_percent = %v, ожидалось 75", food.BudgetUsagePercent)
	}
	if food.OverBudget {
		t.Error("еда: over_budget не должен быть выставлен при 75%")
	}

	transport, ok := byName["транспорт"]
	if !ok {
		t.Fatalf("в отчёте нет категории 'транспорт'")
	}
	if !transport.OverBudget {
		t.Errorf("транспорт: ожидалось превышение бюджета, получено %+v", transport)
	}
	if transport.BudgetUsagePercent != 125 {
		t.Errorf("транспорт: budget_usage_percent = %v, ожидалось 125", transport.BudgetUsagePercent)
	}

	// Категория без трат, но с бюджетом должна присутствовать с нулевыми значениями.
	ent, ok := byName["развлечения"]
	if !ok {
		t.Fatalf("в отчёте нет категории 'развлечения' (бюджет без трат)")
	}
	if ent.Total != 0 || ent.BudgetUsagePercent != 0 || ent.OverBudget {
		t.Errorf("развлечения: неожиданные значения: %+v", ent)
	}

	if summary.Total != 1250 {
		t.Errorf("Total = %v, ожидалось 1250", summary.Total)
	}
	if summary.TotalLimit != 3400 {
		t.Errorf("TotalLimit = %v, ожидалось 3400", summary.TotalLimit)
	}
	if want := domain.BudgetUsagePercent(1250, 3400); summary.BudgetUsagePercent != want {
		t.Errorf("BudgetUsagePercent = %v, ожидалось %v", summary.BudgetUsagePercent, want)
	}
	if summary.BudgetUsagePercent != 36.76 {
		t.Errorf("BudgetUsagePercent = %v, ожидалось 36.76 (округление до 2 знаков)", summary.BudgetUsagePercent)
	}
}

// TestBudgetUsagePercent проверяет граничные случаи расчёта процента.
func TestBudgetUsagePercent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		spent float64
		limit float64
		want  float64
	}{
		{"нет лимита", 500, 0, 0},
		{"отрицательный лимит", 500, -100, 0},
		{"ноль трат", 0, 1000, 0},
		{"ровно лимит", 1000, 1000, 100},
		{"превышение", 1500, 1000, 150},
		{"округление до двух знаков", 1, 3, 33.33},
		{"округление вверх", 2, 3, 66.67},
		{"маленькая доля", 1, 10000, 0.01},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := domain.BudgetUsagePercent(tt.spent, tt.limit); got != tt.want {
				t.Errorf("BudgetUsagePercent(%v, %v) = %v, ожидалось %v", tt.spent, tt.limit, got, tt.want)
			}
		})
	}
}

// TestBulkAddTransactions проверяет конкурентное добавление: все транзакции
// сохраняются, а невалидные попадают в ошибки с исходными индексами.
func TestBulkAddTransactions(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newService()

	const total = 100
	txs := make([]domain.Transaction, 0, total+2)
	for i := 1; i <= total; i++ {
		txs = append(txs, domain.Transaction{
			Amount:   float64(i),
			Category: fmt.Sprintf("cat-%d", i%5),
			Date:     time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		})
	}
	// Две заведомо невалидные транзакции в середину пачки.
	txs = append(txs, domain.Transaction{Amount: 0, Category: "еда"})
	txs = append(txs, domain.Transaction{Amount: 100, Category: "  "})

	result, err := svc.BulkAddTransactions(ctx, txs, 8)
	if err != nil {
		t.Fatalf("BulkAddTransactions() error = %v", err)
	}
	if len(result.Imported) != total {
		t.Errorf("импортировано %d, ожидалось %d", len(result.Imported), total)
	}
	if len(result.Errors) != 2 {
		t.Fatalf("ошибок %d, ожидалось 2: %+v", len(result.Errors), result.Errors)
	}
	if result.Errors[0].Index != total+1 || result.Errors[1].Index != total+2 {
		t.Errorf("индексы ошибок = %d, %d; ожидались %d, %d",
			result.Errors[0].Index, result.Errors[1].Index, total+1, total+2)
	}

	stored, err := svc.ListTransactions(ctx)
	if err != nil {
		t.Fatalf("ListTransactions() error = %v", err)
	}
	if len(stored) != total {
		t.Errorf("в хранилище %d транзакций, ожидалось %d", len(stored), total)
	}

	// Все ID должны быть уникальны (нет гонок при генерации идентификаторов).
	seen := make(map[int64]struct{}, len(stored))
	for _, tx := range stored {
		if _, dup := seen[tx.ID]; dup {
			t.Fatalf("дублирующийся ID = %d", tx.ID)
		}
		seen[tx.ID] = struct{}{}
	}
}

// TestBulkAddTransactionsRespectsBudget проверяет, что бизнес-правило лимита
// работает и в конкурентном режиме: сумма по категории не превышает бюджет.
func TestBulkAddTransactionsRespectsBudget(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newService()

	if _, err := svc.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 1000}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}

	// 10 транзакций по 150 — в лимит 1000 проходит только 6 (900), седьмая
	// превысила бы лимит. Пул должен отклонить «лишние» без гонок.
	txs := make([]domain.Transaction, 10)
	for i := range txs {
		txs[i] = domain.Transaction{Amount: 150, Category: "еда", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)}
	}

	result, err := svc.BulkAddTransactions(ctx, txs, 4)
	if err != nil {
		t.Fatalf("BulkAddTransactions() error = %v", err)
	}
	if len(result.Imported) == 0 {
		t.Fatalf("ожидались успешно добавленные транзакции")
	}
	if len(result.Imported)+len(result.Errors) != len(txs) {
		t.Errorf("обработано %d из %d", len(result.Imported)+len(result.Errors), len(txs))
	}

	spent, err := svc.ListTransactions(ctx)
	if err != nil {
		t.Fatalf("ListTransactions() error = %v", err)
	}
	var sum float64
	for _, tx := range spent {
		sum += tx.Amount
	}
	if sum > 1000 {
		t.Errorf("сумма расходов %v превысила лимит 1000", sum)
	}
}

// TestBulkAddTransactionsCanceled проверяет, что отмена контекста прерывает
// обработку: часть элементов отклоняется, а не зависает.
func TestBulkAddTransactionsCanceled(t *testing.T) {
	t.Parallel()

	svc := newService()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	txs := make([]domain.Transaction, 5)
	for i := range txs {
		txs[i] = domain.Transaction{Amount: 100, Category: "еда", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)}
	}

	result, err := svc.BulkAddTransactions(ctx, txs, 2)
	if err != nil {
		t.Fatalf("BulkAddTransactions() error = %v", err)
	}
	if len(result.Imported) != 0 {
		t.Errorf("при отменённом контексте импортировано %d транзакций", len(result.Imported))
	}
	if len(result.Errors) != len(txs) {
		t.Errorf("ошибок %d, ожидалось %d", len(result.Errors), len(txs))
	}
	for _, item := range result.Errors {
		if item.Message != context.Canceled.Error() {
			t.Errorf("неожиданная ошибка элемента: %q", item.Message)
		}
	}
}

// TestBulkAddTransactionsEmpty проверяет пустую пачку.
func TestBulkAddTransactionsEmpty(t *testing.T) {
	t.Parallel()

	svc := newService()
	result, err := svc.BulkAddTransactions(context.Background(), nil, 4)
	if err != nil {
		t.Fatalf("BulkAddTransactions(nil) error = %v", err)
	}
	if len(result.Imported) != 0 || len(result.Errors) != 0 {
		t.Errorf("ожидался пустой результат, получено %+v", result)
	}
}

// TestBulkAddTransactionsConcurrentSafety запускает несколько пачек
// параллельно, чтобы под -race поймать гонки при инвалидации кэша и записи.
func TestBulkAddTransactionsConcurrentSafety(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := usecase.New(memory.New(), newFakeCache())

	const goroutines = 4
	const perBatch = 25

	var wg sync.WaitGroup
	wg.Add(goroutines)
	errCh := make(chan error, goroutines)

	for g := 0; g < goroutines; g++ {
		go func(g int) {
			defer wg.Done()
			txs := make([]domain.Transaction, perBatch)
			for i := range txs {
				txs[i] = domain.Transaction{
					Amount:   float64(i + 1),
					Category: fmt.Sprintf("cat-%d", g),
					Date:     time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
				}
			}
			result, err := svc.BulkAddTransactions(ctx, txs, 4)
			if err != nil {
				errCh <- err
				return
			}
			if len(result.Imported) != perBatch {
				errCh <- fmt.Errorf("goroutine %d: импортировано %d из %d", g, len(result.Imported), perBatch)
			}
		}(g)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Error(err)
	}

	all, err := svc.ListTransactions(ctx)
	if err != nil {
		t.Fatalf("ListTransactions() error = %v", err)
	}
	if len(all) != goroutines*perBatch {
		t.Errorf("сохранено %d транзакций, ожидалось %d", len(all), goroutines*perBatch)
	}
}
