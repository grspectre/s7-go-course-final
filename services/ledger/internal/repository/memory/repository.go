// Package memory реализует in-memory хранилище Ledger.
//
// Оно предназначено для unit-тестов бизнес-логики без PostgreSQL и полностью
// повторяет контракт репозитория Postgres: валидация лимита, нормализация
// категорий, сортировки и не-nil пустые срезы.
package memory

import (
	"context"
	"sort"
	"sync"
	"time"

	"s7-go-course-final/services/ledger/internal/domain"
)

// Repository — потокобезопасное in-memory хранилище.
type Repository struct {
	mu           sync.RWMutex
	transactions []domain.Transaction
	budgets      map[string]domain.Budget
}

// New создаёт пустое in-memory хранилище.
func New() *Repository {
	return &Repository{
		transactions: make([]domain.Transaction, 0),
		budgets:      make(map[string]domain.Budget),
	}
}

// SetBudget сохраняет бюджет по нормализованной категории.
func (r *Repository) SetBudget(_ context.Context, b domain.Budget) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.budgets[b.Category] = b
	return nil
}

// ListBudgets возвращает отсортированную копию бюджетов.
func (r *Repository) ListBudgets(_ context.Context) ([]domain.Budget, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]domain.Budget, 0, len(r.budgets))
	for _, b := range r.budgets {
		result = append(result, b)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Category < result[j].Category
	})
	return result, nil
}

// AddTransaction проверяет лимит и добавляет транзакцию.
func (r *Repository) AddTransaction(_ context.Context, tx domain.Transaction) (domain.Transaction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if tx.ID == 0 {
		tx.ID = int64(len(r.transactions) + 1)
	}

	if budget, exists := r.budgets[tx.Category]; exists {
		spent := r.sumLocked(tx.Category)
		if spent+tx.Amount > budget.Limit {
			return domain.Transaction{}, domain.NewBudgetExceeded(budget.Category, budget.Limit, spent, tx.Amount)
		}
	}

	tx.Date = domain.DateOnly(tx.Date)
	r.transactions = append(r.transactions, tx)
	return tx, nil
}

// ListTransactions возвращает копию транзакций.
func (r *Repository) ListTransactions(_ context.Context) ([]domain.Transaction, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]domain.Transaction, len(r.transactions))
	copy(result, r.transactions)
	return result, nil
}

// SumByCategory возвращает сумму расходов по категории.
func (r *Repository) SumByCategory(_ context.Context, category string) (float64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.sumLocked(category), nil
}

// sumLocked считает расходы по категории при удержанной блокировке.
func (r *Repository) sumLocked(category string) float64 {
	var total float64
	for _, tx := range r.transactions {
		if tx.Category == category {
			total += tx.Amount
		}
	}
	return total
}

// CategoryTotals агрегирует расходы по категориям за интервал [from, to].
func (r *Repository) CategoryTotals(_ context.Context, from, to time.Time) ([]domain.ReportCategory, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	totals := make(map[string]float64)
	for _, tx := range r.transactions {
		day := domain.DateOnly(tx.Date)
		if day.Before(from) || day.After(to) {
			continue
		}
		totals[tx.Category] += tx.Amount
	}

	categories := make([]string, 0, len(totals))
	for category := range totals {
		categories = append(categories, category)
	}
	sort.Strings(categories)

	result := make([]domain.ReportCategory, 0, len(categories))
	for _, category := range categories {
		result = append(result, domain.ReportCategory{Category: category, Total: totals[category]})
	}
	return result, nil
}

// Reset полностью очищает хранилище.
func (r *Repository) Reset(_ context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.transactions = make([]domain.Transaction, 0)
	r.budgets = make(map[string]domain.Budget)
	return nil
}
