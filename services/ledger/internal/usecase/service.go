// Package usecase содержит бизнес-логику сервиса Ledger: проверку лимитов
// бюджетов, расчёт отчётов, импорт/экспорт CSV и массовое добавление
// транзакций. Пакет зависит только от абстракций (интерфейсов) хранилища
// и кэша, поэтому легко тестируется без PostgreSQL и Redis.
package usecase

import (
	"context"
	"log"
	"sort"
	"time"

	"s7-go-course-final/services/ledger/internal/cache"
	"s7-go-course-final/services/ledger/internal/domain"
)

// dbOpTimeout ограничивает длительность операций с хранилищем.
const dbOpTimeout = 5 * time.Second

// Repository — абстракция хранилища транзакций и бюджетов.
type Repository interface {
	SetBudget(ctx context.Context, b domain.Budget) error
	ListBudgets(ctx context.Context) ([]domain.Budget, error)
	AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error)
	ListTransactions(ctx context.Context) ([]domain.Transaction, error)
	SumByCategory(ctx context.Context, category string) (float64, error)
	CategoryTotals(ctx context.Context, from, to time.Time) ([]domain.ReportCategory, error)
	Reset(ctx context.Context) error
}

// ImportError — ошибка обработки одной строки/элемента импорта.
type ImportError struct {
	Index   int
	Message string
}

// ImportResult — результат массового импорта.
type ImportResult struct {
	Imported []domain.Transaction
	Errors   []ImportError
}

// Service — бизнес-логика сервиса Ledger.
type Service struct {
	repo  Repository
	cache cache.Cache
}

// New создаёт сервис поверх хранилища и (опционально) кэша.
func New(repo Repository, cache cache.Cache) *Service {
	return &Service{repo: repo, cache: cache}
}

// SetBudget валидирует и сохраняет бюджет, инвалидируя связанный кэш.
func (s *Service) SetBudget(ctx context.Context, b domain.Budget) (domain.Budget, error) {
	if err := b.Validate(); err != nil {
		return domain.Budget{}, err
	}
	b.Category = domain.NormalizeCategory(b.Category)

	ctx, cancel := context.WithTimeout(ctx, dbOpTimeout)
	defer cancel()

	if err := s.repo.SetBudget(ctx, b); err != nil {
		return domain.Budget{}, err
	}

	// Отчёт содержит лимиты и проценты по бюджетам, поэтому изменение бюджета
	// делает невалидным и кэш бюджетов, и кэш отчётов.
	s.invalidateBudgets(ctx)
	s.invalidateReports(ctx)
	return b, nil
}

// ListBudgets возвращает бюджеты с кэшированием списка (TTL 20 секунд).
func (s *Service) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	if s.cache != nil {
		var cached []domain.Budget
		if s.cache.GetBudgets(ctx, &cached) {
			log.Printf("cache hit: %s", cache.BudgetsKey)
			if cached == nil {
				cached = []domain.Budget{}
			}
			return cached, nil
		}
	}

	ctx, cancel := context.WithTimeout(ctx, dbOpTimeout)
	defer cancel()

	result, err := s.repo.ListBudgets(ctx)
	if err != nil {
		return nil, err
	}
	if result == nil {
		result = []domain.Budget{}
	}

	if s.cache != nil {
		if err := s.cache.SetBudgets(ctx, result); err != nil {
			log.Printf("cache set %s failed: %v", cache.BudgetsKey, err)
		} else {
			log.Printf("cache miss -> set: %s", cache.BudgetsKey)
		}
	}
	return result, nil
}

// GetBudget возвращает бюджет по категории (без учёта регистра).
func (s *Service) GetBudget(ctx context.Context, category string) (domain.Budget, bool) {
	budgets, err := s.ListBudgets(ctx)
	if err != nil {
		return domain.Budget{}, false
	}
	norm := domain.NormalizeCategory(category)
	for _, b := range budgets {
		if domain.NormalizeCategory(b.Category) == norm {
			return b, true
		}
	}
	return domain.Budget{}, false
}

// AddTransaction валидирует, проверяет лимит и сохраняет транзакцию.
func (s *Service) AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	saved, err := s.addTransaction(ctx, tx)
	if err != nil {
		return domain.Transaction{}, err
	}
	s.invalidateReports(ctx)
	return saved, nil
}

// addTransaction — ядро добавления транзакции без сброса кэша отчётов.
// Вынесено отдельно, чтобы пачка транзакций сбрасывала кэш один раз, а не
// после каждой вставки.
func (s *Service) addTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	if tx.Date.IsZero() {
		tx.Date = time.Now()
	}
	if err := tx.Validate(); err != nil {
		return domain.Transaction{}, err
	}
	tx.Category = domain.NormalizeCategory(tx.Category)
	tx.Date = domain.DateOnly(tx.Date)

	ctx, cancel := context.WithTimeout(ctx, dbOpTimeout)
	defer cancel()

	return s.repo.AddTransaction(ctx, tx)
}

// ListTransactions возвращает все транзакции.
func (s *Service) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	ctx, cancel := context.WithTimeout(ctx, dbOpTimeout)
	defer cancel()

	result, err := s.repo.ListTransactions(ctx)
	if err != nil {
		return nil, err
	}
	if result == nil {
		result = []domain.Transaction{}
	}
	return result, nil
}

// ImportTransactions добавляет несколько транзакций, собирая ошибки по
// каждому элементу. Валидные элементы сохраняются, невалидные — попадают
// в ImportResult.Errors.
func (s *Service) ImportTransactions(ctx context.Context, txs []domain.Transaction) (ImportResult, error) {
	result := ImportResult{
		Imported: make([]domain.Transaction, 0, len(txs)),
		Errors:   make([]ImportError, 0),
	}
	for i, tx := range txs {
		saved, err := s.addTransaction(ctx, tx)
		if err != nil {
			result.Errors = append(result.Errors, ImportError{Index: i + 1, Message: err.Error()})
			continue
		}
		result.Imported = append(result.Imported, saved)
	}
	s.invalidateReports(ctx)
	return result, nil
}

// GetReportSummary строит сводный отчёт с кэшированием в Redis.
//
// Каждая категория дополняется лимитом бюджета и процентом его выполнения,
// поэтому по отчёту сразу видно, насколько исчерпан лимит. Категории, для
// которых задан бюджет, но ещё нет трат, тоже попадают в отчёт (Total = 0),
// чтобы в интерфейсе был виден весь план расходов.
//
// Ключ кэша: report:summary:<YYYY-MM-DD>:<YYYY-MM-DD>, TTL 30 секунд.
func (s *Service) GetReportSummary(ctx context.Context, from, to time.Time) (domain.ReportSummary, error) {
	from = domain.DateOnly(from)
	to = domain.DateOnly(to)
	if to.Before(from) {
		return domain.ReportSummary{}, domain.ErrInvalidDateRange
	}

	fromStr := from.Format(time.DateOnly)
	toStr := to.Format(time.DateOnly)
	key := cache.ReportKey(fromStr, toStr)

	if s.cache != nil {
		if summary, ok := s.cache.GetReportSummary(ctx, key); ok {
			log.Printf("cache hit: %s", key)
			return summary, nil
		}
	}

	ctx, cancel := context.WithTimeout(ctx, dbOpTimeout)
	defer cancel()

	items, err := s.repo.CategoryTotals(ctx, from, to)
	if err != nil {
		return domain.ReportSummary{}, err
	}

	summary := domain.ReportSummary{
		From:       fromStr,
		To:         toStr,
		ByCategory: s.applyBudgets(ctx, items),
	}
	for i := range summary.ByCategory {
		item := &summary.ByCategory[i]
		item.BudgetUsagePercent = domain.BudgetUsagePercent(item.Total, item.Limit)
		item.OverBudget = item.Limit > 0 && item.Total > item.Limit
		summary.Total += item.Total
		summary.TotalLimit += item.Limit
	}
	summary.BudgetUsagePercent = domain.BudgetUsagePercent(summary.Total, summary.TotalLimit)

	if s.cache != nil {
		s.cache.SetReportSummary(ctx, key, summary)
	}
	return summary, nil
}

// applyBudgets дополняет агрегаты по категориям лимитами бюджетов и добавляет
// категории, по которым задан бюджет, но нет трат за период. Результат
// отсортирован по названию категории.
func (s *Service) applyBudgets(ctx context.Context, items []domain.ReportCategory) []domain.ReportCategory {
	budgets, err := s.ListBudgets(ctx)
	if err != nil {
		log.Printf("failed to load budgets for report: %v", err)
		if items == nil {
			return []domain.ReportCategory{}
		}
		return items
	}
	if len(budgets) == 0 {
		if items == nil {
			return []domain.ReportCategory{}
		}
		return items
	}

	limits := make(map[string]float64, len(budgets))
	for _, b := range budgets {
		limits[domain.NormalizeCategory(b.Category)] = b.Limit
	}

	seen := make(map[string]struct{}, len(items))
	result := make([]domain.ReportCategory, 0, len(items)+len(budgets))
	for _, item := range items {
		key := domain.NormalizeCategory(item.Category)
		item.Limit = limits[key]
		seen[key] = struct{}{}
		result = append(result, item)
	}
	for _, b := range budgets {
		key := domain.NormalizeCategory(b.Category)
		if _, ok := seen[key]; ok {
			continue
		}
		result = append(result, domain.ReportCategory{Category: b.Category, Limit: b.Limit})
	}

	sort.Slice(result, func(i, j int) bool { return result[i].Category < result[j].Category })
	return result
}

// Reset очищает хранилище и связанный кэш.
func (s *Service) Reset(ctx context.Context) error {
	if err := s.repo.Reset(ctx); err != nil {
		return err
	}
	if s.cache != nil {
		s.cache.InvalidateReports(ctx)
		s.cache.InvalidateBudgets(ctx)
	}
	return nil
}

func (s *Service) invalidateBudgets(ctx context.Context) {
	if s.cache != nil {
		s.cache.InvalidateBudgets(ctx)
	}
}

func (s *Service) invalidateReports(ctx context.Context) {
	if s.cache != nil {
		s.cache.InvalidateReports(ctx)
	}
}
