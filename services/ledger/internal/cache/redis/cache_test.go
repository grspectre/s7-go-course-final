package redis_test

import (
	"context"
	"os"
	"testing"
	"time"

	"s7-go-course-final/services/ledger/internal/cache"
	rediscache "s7-go-course-final/services/ledger/internal/cache/redis"
	"s7-go-course-final/services/ledger/internal/domain"
)

// TestCacheIntegration проверяет кэш отчётов и бюджетов на реальном Redis.
// Тест пропускается, если REDIS_ADDR не задан или Redis недоступен.
func TestCacheIntegration(t *testing.T) {
	if os.Getenv("REDIS_ADDR") == "" {
		t.Skip("REDIS_ADDR не задан: интеграционный тест Redis пропущен")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	store, err := rediscache.NewFromEnv(ctx)
	if err != nil {
		t.Skipf("Redis недоступен: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	summary := domain.ReportSummary{
		From:       "2026-05-01",
		To:         "2026-05-31",
		Total:      650,
		ByCategory: []domain.ReportCategory{{Category: "еда", Total: 650}},
	}
	key := cache.ReportKey(summary.From, summary.To)

	// Начальное состояние: кэш пуст.
	store.InvalidateReports(ctx)
	if _, ok := store.GetReportSummary(ctx, key); ok {
		t.Fatalf("ожидался cache miss для %s", key)
	}

	store.SetReportSummary(ctx, key, summary)

	got, ok := store.GetReportSummary(ctx, key)
	if !ok {
		t.Fatalf("ожидался cache hit для %s", key)
	}
	if got.Total != 650 || len(got.ByCategory) != 1 {
		t.Errorf("неожиданное значение из кэша: %+v", got)
	}

	store.InvalidateReports(ctx)
	if _, ok := store.GetReportSummary(ctx, key); ok {
		t.Errorf("после инвалидации ожидался cache miss")
	}
}
