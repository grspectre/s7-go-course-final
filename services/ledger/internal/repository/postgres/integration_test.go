package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"s7-go-course-final/services/ledger/internal/domain"
	"s7-go-course-final/services/ledger/internal/repository/postgres"
)

// openTestRepository открывает PostgreSQL, если задан DATABASE_URL и БД
// доступна, иначе пропускает интеграционный тест.
func openTestRepository(t *testing.T) *postgres.Repository {
	t.Helper()

	if os.Getenv("DATABASE_URL") == "" {
		t.Skip("DATABASE_URL не задан: интеграционный тест PostgreSQL пропущен")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	database, err := postgres.Open(ctx)
	if err != nil {
		t.Skipf("PostgreSQL недоступен: %v", err)
	}

	repo := postgres.New(database)
	t.Cleanup(func() { _ = repo.Close() })

	if err := repo.Reset(ctx); err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	t.Cleanup(func() { _ = repo.Reset(context.Background()) })

	return repo
}

// TestPostgresRepository проверяет базовый сценарий хранилища на PostgreSQL.
func TestPostgresRepository(t *testing.T) {
	repo := openTestRepository(t)
	ctx := context.Background()

	if err := repo.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 5000}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}

	saved, err := repo.AddTransaction(ctx, domain.Transaction{
		Amount: 1500.5, Category: "еда", Description: "Супермаркет", Date: time.Now(),
	})
	if err != nil {
		t.Fatalf("AddTransaction() error = %v", err)
	}
	if saved.ID == 0 {
		t.Error("ожидался назначенный ID из PostgreSQL")
	}

	if _, err := repo.AddTransaction(ctx, domain.Transaction{Amount: 4000, Category: "еда"}); !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Errorf("ожидалась ErrBudgetExceeded, получено %v", err)
	}

	txs, err := repo.ListTransactions(ctx)
	if err != nil {
		t.Fatalf("ListTransactions() error = %v", err)
	}
	if len(txs) != 1 || txs[0].Amount != 1500.5 {
		t.Errorf("неожиданный список транзакций: %+v", txs)
	}

	budgets, err := repo.ListBudgets(ctx)
	if err != nil {
		t.Fatalf("ListBudgets() error = %v", err)
	}
	if len(budgets) != 1 || budgets[0].Category != "еда" || budgets[0].Limit != 5000 {
		t.Errorf("неожиданный список бюджетов: %+v", budgets)
	}

	from := time.Now().AddDate(0, -1, 0)
	to := time.Now()
	totals, err := repo.CategoryTotals(ctx, domain.DateOnly(from), domain.DateOnly(to))
	if err != nil {
		t.Fatalf("CategoryTotals() error = %v", err)
	}
	if len(totals) != 1 || totals[0].Category != "еда" || totals[0].Total != 1500.5 {
		t.Errorf("неожиданная агрегация: %+v", totals)
	}
}
