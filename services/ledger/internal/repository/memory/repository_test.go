package memory_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"s7-go-course-final/services/ledger/internal/domain"
	"s7-go-course-final/services/ledger/internal/repository/memory"
)

// TestRepositoryBudgetLimit проверяет, что in-memory хранилище соблюдает
// бизнес-правило лимита так же, как PostgreSQL-реализация.
//
// Нормализация категорий — обязанность слоя usecase, поэтому в тест подаются
// уже нормализованные (нижний регистр) значения.
func TestRepositoryBudgetLimit(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	repo := memory.New()

	if err := repo.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 1000}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}

	if _, err := repo.AddTransaction(ctx, domain.Transaction{Amount: 600, Category: "еда"}); err != nil {
		t.Fatalf("AddTransaction() в пределах лимита error = %v", err)
	}
	if _, err := repo.AddTransaction(ctx, domain.Transaction{Amount: 500, Category: "еда"}); !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("ожидалась ErrBudgetExceeded, получено %v", err)
	}
	// Ровно на границе лимита добавление разрешено.
	if _, err := repo.AddTransaction(ctx, domain.Transaction{Amount: 400, Category: "еда"}); err != nil {
		t.Fatalf("AddTransaction() на границе лимита error = %v", err)
	}

	spent, err := repo.SumByCategory(ctx, "еда")
	if err != nil {
		t.Fatalf("SumByCategory() error = %v", err)
	}
	if spent != 1000 {
		t.Errorf("spent = %v, ожидалось 1000", spent)
	}
}

// TestRepositoryCategoryTotals проверяет агрегацию за интервал.
func TestRepositoryCategoryTotals(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	repo := memory.New()

	mustAdd := func(amount float64, category string, date time.Time) {
		t.Helper()
		if _, err := repo.AddTransaction(ctx, domain.Transaction{Amount: amount, Category: category, Date: date}); err != nil {
			t.Fatalf("AddTransaction() error = %v", err)
		}
	}
	may := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	mustAdd(100, "еда", may)
	mustAdd(50, "еда", may.AddDate(0, 0, 1))
	mustAdd(200, "транспорт", may)
	mustAdd(999, "еда", time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))

	items, err := repo.CategoryTotals(ctx, may, time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("CategoryTotals() error = %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("категорий = %d, ожидалось 2: %+v", len(items), items)
	}
	if items[0].Category != "еда" || items[0].Total != 150 {
		t.Errorf("неверный агрегат 'еда': %+v", items[0])
	}
	if items[1].Category != "транспорт" || items[1].Total != 200 {
		t.Errorf("неверный агрегат 'транспорт': %+v", items[1])
	}
}

// TestRepositoryReset проверяет полную очистку хранилища.
func TestRepositoryReset(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	repo := memory.New()

	if err := repo.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 100}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}
	if _, err := repo.AddTransaction(ctx, domain.Transaction{Amount: 10, Category: "еда"}); err != nil {
		t.Fatalf("AddTransaction() error = %v", err)
	}

	if err := repo.Reset(ctx); err != nil {
		t.Fatalf("Reset() error = %v", err)
	}

	txs, err := repo.ListTransactions(ctx)
	if err != nil {
		t.Fatalf("ListTransactions() error = %v", err)
	}
	if len(txs) != 0 {
		t.Errorf("после Reset осталось %d транзакций", len(txs))
	}
	budgets, err := repo.ListBudgets(ctx)
	if err != nil {
		t.Fatalf("ListBudgets() error = %v", err)
	}
	if len(budgets) != 0 {
		t.Errorf("после Reset осталось %d бюджетов", len(budgets))
	}
}

// TestRepositoryListBudgetsSorted проверяет сортировку и копирование бюджетов.
func TestRepositoryListBudgetsSorted(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	repo := memory.New()
	for _, category := range []string{"транспорт", "еда", "книги"} {
		if err := repo.SetBudget(ctx, domain.Budget{Category: category, Limit: 100}); err != nil {
			t.Fatalf("SetBudget(%q) error = %v", category, err)
		}
	}

	budgets, err := repo.ListBudgets(ctx)
	if err != nil {
		t.Fatalf("ListBudgets() error = %v", err)
	}
	want := []string{"еда", "книги", "транспорт"}
	for i, category := range want {
		if budgets[i].Category != category {
			t.Errorf("budgets[%d] = %q, ожидалось %q", i, budgets[i].Category, category)
		}
	}
}
