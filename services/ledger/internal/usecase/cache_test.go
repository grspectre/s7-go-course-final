package usecase_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"s7-go-course-final/services/ledger/internal/cache"
	"s7-go-course-final/services/ledger/internal/domain"
	"s7-go-course-final/services/ledger/internal/repository/memory"
	"s7-go-course-final/services/ledger/internal/usecase"
)

// fakeCache — простая in-memory реализация cache.Cache для проверки логики
// кэширования и инвалидации без Redis. Защищена мьютексом: сервис вызывает
// кэш из конкурентных обработчиков (как и настоящий клиент Redis).
type fakeCache struct {
	mu      sync.Mutex
	reports map[string]domain.ReportSummary
	budgets []domain.Budget
	hits    int
	sets    int
}

func newFakeCache() *fakeCache {
	return &fakeCache{reports: make(map[string]domain.ReportSummary)}
}

func (f *fakeCache) GetReportSummary(_ context.Context, key string) (domain.ReportSummary, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	summary, ok := f.reports[key]
	if ok {
		f.hits++
	}
	return summary, ok
}

func (f *fakeCache) SetReportSummary(_ context.Context, key string, summary domain.ReportSummary) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports[key] = summary
	f.sets++
}

func (f *fakeCache) GetBudgets(_ context.Context, dst any) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	target, ok := dst.(*[]domain.Budget)
	if !ok || f.budgets == nil {
		return false
	}
	*target = f.budgets
	return true
}

func (f *fakeCache) SetBudgets(_ context.Context, value any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if budgets, ok := value.([]domain.Budget); ok {
		f.budgets = budgets
	}
	return nil
}

func (f *fakeCache) InvalidateReports(_ context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = make(map[string]domain.ReportSummary)
}

func (f *fakeCache) InvalidateBudgets(_ context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.budgets = nil
}

// stats возвращает счётчики попаданий и записей в кэш.
func (f *fakeCache) stats() (hits, sets int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits, f.sets
}

// reportCount возвращает число закэшированных отчётов.
func (f *fakeCache) reportCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reports)
}

// Проверяем, что fakeCache реализует абстракцию.
var _ cache.Cache = (*fakeCache)(nil)

// TestReportCacheHit проверяет попадание в кэш и инвалидацию при добавлении.
func TestReportCacheHit(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	fake := newFakeCache()
	svc := usecase.New(memory.New(), fake)

	if _, err := svc.AddTransaction(ctx, domain.Transaction{
		Amount: 100, Category: "еда", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("AddTransaction() error = %v", err)
	}

	from := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)

	first, err := svc.GetReportSummary(ctx, from, to)
	if err != nil {
		t.Fatalf("GetReportSummary() error = %v", err)
	}
	if first.Total != 100 {
		t.Errorf("Total = %v, ожидалось 100", first.Total)
	}
	if _, sets := fake.stats(); sets != 1 {
		t.Errorf("ожидалась одна запись в кэш, получено %d", sets)
	}

	second, err := svc.GetReportSummary(ctx, from, to)
	if err != nil {
		t.Fatalf("GetReportSummary() error = %v", err)
	}
	if second.Total != 100 {
		t.Errorf("Total из кэша = %v, ожидалось 100", second.Total)
	}
	if hits, _ := fake.stats(); hits != 1 {
		t.Errorf("ожидалось одно попадание в кэш, получено %d", hits)
	}

	// Новая транзакция должна инвалидировать кэш отчётов.
	if _, err := svc.AddTransaction(ctx, domain.Transaction{
		Amount: 50, Category: "еда", Date: time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("AddTransaction() error = %v", err)
	}
	if got := fake.reportCount(); got != 0 {
		t.Errorf("после добавления транзакции кэш должен быть пуст, осталось %d", got)
	}

	third, err := svc.GetReportSummary(ctx, from, to)
	if err != nil {
		t.Fatalf("GetReportSummary() error = %v", err)
	}
	if third.Total != 150 {
		t.Errorf("Total = %v, ожидалось 150", third.Total)
	}
}

// TestBudgetsCache проверяет кэширование списка бюджетов и его инвалидацию.
func TestBudgetsCache(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	fake := newFakeCache()
	svc := usecase.New(memory.New(), fake)

	if _, err := svc.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 1000}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}
	if _, err := svc.ListBudgets(ctx); err != nil {
		t.Fatalf("ListBudgets() error = %v", err)
	}
	if len(fake.budgets) != 1 {
		t.Errorf("ожидался 1 закэшированный бюджет, получено %d", len(fake.budgets))
	}

	// Изменение бюджета должно инвалидировать кэш.
	if _, err := svc.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 2000}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}
	if fake.budgets != nil {
		t.Errorf("после изменения бюджета кэш должен быть очищен")
	}
}

// TestSetBudgetInvalidatesReportCache — регрессия: отчёт содержит лимиты и
// проценты, поэтому изменение бюджета обязано сбрасывать и кэш отчётов.
// Иначе после правки лимита отчёт ещё до 30 секунд показывал бы старые данные.
func TestSetBudgetInvalidatesReportCache(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	fake := newFakeCache()
	svc := usecase.New(memory.New(), fake)

	from := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)

	if _, err := svc.AddTransaction(ctx, domain.Transaction{
		Amount: 100, Category: "еда", Date: from,
	}); err != nil {
		t.Fatalf("AddTransaction() error = %v", err)
	}

	first, err := svc.GetReportSummary(ctx, from, to)
	if err != nil {
		t.Fatalf("GetReportSummary() error = %v", err)
	}
	if first.ByCategory[0].Limit != 0 {
		t.Fatalf("до установки бюджета limit = %v, ожидалось 0", first.ByCategory[0].Limit)
	}

	if _, err := svc.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 500}); err != nil {
		t.Fatalf("SetBudget() error = %v", err)
	}
	if got := fake.reportCount(); got != 0 {
		t.Fatalf("после SetBudget кэш отчётов должен быть пуст, осталось %d", got)
	}

	second, err := svc.GetReportSummary(ctx, from, to)
	if err != nil {
		t.Fatalf("GetReportSummary() error = %v", err)
	}
	if second.ByCategory[0].Limit != 500 {
		t.Errorf("limit после установки бюджета = %v, ожидалось 500", second.ByCategory[0].Limit)
	}
	if second.ByCategory[0].BudgetUsagePercent != 20 {
		t.Errorf("budget_usage_percent = %v, ожидалось 20", second.ByCategory[0].BudgetUsagePercent)
	}
}
