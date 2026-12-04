// Package cache определяет абстракцию TTL-кэша отчётов и бюджетов,
// используемую слоем бизнес-логики, а также общие соглашения о ключах.
//
// Конкретная реализация находится в подпакете redis. Слой usecase зависит
// только от этого интерфейса и не знает, что под ним Redis.
package cache

import (
	"context"
	"time"

	"s7-go-course-final/services/ledger/internal/domain"
)

// Соглашения о ключах и TTL.
const (
	// BudgetsKey — ключ кэша списка бюджетов.
	BudgetsKey = "budgets:all"
	// BudgetsTTL — время жизни кэша списка бюджетов.
	BudgetsTTL = 20 * time.Second
	// ReportKeyPrefix — префикс ключей кэша отчётов.
	ReportKeyPrefix = "report:summary:"
	// ReportTTL — время жизни кэша сводного отчёта.
	ReportTTL = 30 * time.Second
)

// ReportKey формирует ключ кэша отчёта: report:summary:<from>:<to>.
func ReportKey(from, to string) string {
	return ReportKeyPrefix + from + ":" + to
}

// Cache — абстракция TTL-кэша. Реализация должна быть безопасна при
// недоступном хранилище (операции становятся no-op).
type Cache interface {
	// GetReportSummary возвращает закэшированный отчёт, если он есть.
	GetReportSummary(ctx context.Context, key string) (domain.ReportSummary, bool)
	// SetReportSummary сохраняет отчёт в кэш с TTL ReportTTL.
	SetReportSummary(ctx context.Context, key string, summary domain.ReportSummary)
	// GetBudgets читает закэшированный список бюджетов в dst.
	GetBudgets(ctx context.Context, dst any) bool
	// SetBudgets сохраняет список бюджетов в кэш с TTL BudgetsTTL.
	SetBudgets(ctx context.Context, value any) error
	// InvalidateReports удаляет все закэшированные отчёты.
	InvalidateReports(ctx context.Context)
	// InvalidateBudgets удаляет кэш списка бюджетов.
	InvalidateBudgets(ctx context.Context)
}
