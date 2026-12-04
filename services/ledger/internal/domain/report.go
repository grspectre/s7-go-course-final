package domain

import "math"

// ReportCategory — суммарные расходы по одной категории и выполнение бюджета.
//
// Limit равен 0, если бюджет по категории не задан: тогда BudgetUsagePercent
// и OverBudget остаются нулевыми, чтобы не показывать фиктивное «выполнение».
type ReportCategory struct {
	Category string `json:"category"`
	// Total — потрачено по категории за период отчёта.
	Total float64 `json:"total"`
	// Limit — установленный лимит бюджета по категории (0 — бюджет не задан).
	Limit float64 `json:"limit"`
	// BudgetUsagePercent — процент выполнения бюджета: Total / Limit * 100.
	BudgetUsagePercent float64 `json:"budget_usage_percent"`
	// OverBudget — true, если расходы строго превысили лимит.
	OverBudget bool `json:"over_budget"`
}

// BudgetUsagePercent рассчитывает процент выполнения бюджета: spent / limit * 100.
//
// Результат округляется до двух знаков: отчёт читают люди, а «30.007142857»
// в нём выглядит как ошибка. Если лимит не задан (limit <= 0), возвращается 0.
func BudgetUsagePercent(spent, limit float64) float64 {
	if limit <= 0 {
		return 0
	}
	return math.Round(spent/limit*100*100) / 100
}

// ReportSummary — сводный отчёт по категориям за интервал [From, To].
type ReportSummary struct {
	From  string  `json:"from"`
	To    string  `json:"to"`
	Total float64 `json:"total"`
	// TotalLimit — суммарный лимит по категориям, у которых задан бюджет.
	TotalLimit float64 `json:"total_limit"`
	// BudgetUsagePercent — процент выполнения общего лимита: Total / TotalLimit * 100.
	BudgetUsagePercent float64          `json:"budget_usage_percent"`
	ByCategory         []ReportCategory `json:"by_category"`
}
