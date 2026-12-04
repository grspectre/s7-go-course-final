// Package grpc реализует gRPC-сервер сервиса Ledger: маппинг запросов/ответов
// между protobuf и доменными моделями, а также преобразование доменных ошибок
// в канонические gRPC status codes.
package grpc

import (
	"context"
	"errors"
	"log"
	"sort"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	ledgerv1 "s7-go-course-final/gen/ledger/v1"
	"s7-go-course-final/services/ledger/internal/domain"
	"s7-go-course-final/services/ledger/internal/usecase"
)

// Server реализует ledgerv1.LedgerServer поверх бизнес-логики usecase.
type Server struct {
	ledgerv1.UnimplementedLedgerServer
	service *usecase.Service
}

// NewServer создаёт gRPC-сервер Ledger.
func NewServer(service *usecase.Service) *Server {
	return &Server{service: service}
}

// SetBudget создаёт или обновляет бюджет.
func (s *Server) SetBudget(ctx context.Context, req *ledgerv1.SetBudgetRequest) (*ledgerv1.SetBudgetResponse, error) {
	if req.GetBudget() == nil {
		return nil, status.Error(codes.InvalidArgument, "budget is required")
	}

	budget, err := s.service.SetBudget(ctx, budgetFromProto(req.GetBudget()))
	if err != nil {
		return nil, MapError(err)
	}
	return &ledgerv1.SetBudgetResponse{Budget: budgetToProto(budget)}, nil
}

// ListBudgets возвращает все бюджеты.
func (s *Server) ListBudgets(ctx context.Context, _ *ledgerv1.ListBudgetsRequest) (*ledgerv1.ListBudgetsResponse, error) {
	budgets, err := s.service.ListBudgets(ctx)
	if err != nil {
		return nil, MapError(err)
	}

	result := make([]*ledgerv1.Budget, 0, len(budgets))
	for _, b := range budgets {
		result = append(result, budgetToProto(b))
	}
	return &ledgerv1.ListBudgetsResponse{Budgets: result}, nil
}

// AddTransaction добавляет транзакцию.
func (s *Server) AddTransaction(ctx context.Context, req *ledgerv1.AddTransactionRequest) (*ledgerv1.AddTransactionResponse, error) {
	if req.GetTransaction() == nil {
		return nil, status.Error(codes.InvalidArgument, "transaction is required")
	}

	tx, err := transactionFromProto(req.GetTransaction())
	if err != nil {
		return nil, MapError(err)
	}
	saved, err := s.service.AddTransaction(ctx, tx)
	if err != nil {
		return nil, MapError(err)
	}
	return &ledgerv1.AddTransactionResponse{Transaction: transactionToProto(saved)}, nil
}

// ListTransactions возвращает все транзакции.
func (s *Server) ListTransactions(ctx context.Context, _ *ledgerv1.ListTransactionsRequest) (*ledgerv1.ListTransactionsResponse, error) {
	txs, err := s.service.ListTransactions(ctx)
	if err != nil {
		return nil, MapError(err)
	}

	result := make([]*ledgerv1.Transaction, 0, len(txs))
	for _, tx := range txs {
		result = append(result, transactionToProto(tx))
	}
	return &ledgerv1.ListTransactionsResponse{Transactions: result}, nil
}

// GetReportSummary строит сводный отчёт за интервал.
func (s *Server) GetReportSummary(ctx context.Context, req *ledgerv1.GetReportSummaryRequest) (*ledgerv1.GetReportSummaryResponse, error) {
	from, err := domain.ParseDate(req.GetFrom())
	if err != nil || from.IsZero() {
		return nil, status.Error(codes.InvalidArgument, "некорректный параметр from")
	}
	to, err := domain.ParseDate(req.GetTo())
	if err != nil || to.IsZero() {
		return nil, status.Error(codes.InvalidArgument, "некорректный параметр to")
	}
	if to.Before(from) {
		return nil, status.Error(codes.InvalidArgument, "некорректный интервал: from позже to")
	}

	summary, err := s.service.GetReportSummary(ctx, from, to)
	if err != nil {
		return nil, MapError(err)
	}

	items := make([]*ledgerv1.CategoryTotal, 0, len(summary.ByCategory))
	for _, item := range summary.ByCategory {
		items = append(items, categoryTotalToProto(item))
	}
	return &ledgerv1.GetReportSummaryResponse{
		From:               summary.From,
		To:                 summary.To,
		Total:              summary.Total,
		TotalLimit:         summary.TotalLimit,
		BudgetUsagePercent: summary.BudgetUsagePercent,
		ByCategory:         items,
	}, nil
}

// BulkAddTransactions добавляет пачку транзакций конкурентно (worker pool).
//
// Ошибки разбора даты не прерывают запрос: элемент попадает в errors, а
// остальные обрабатываются. Индексы ошибок всегда соответствуют исходному
// порядку элементов запроса (нумерация с 1).
func (s *Server) BulkAddTransactions(ctx context.Context, req *ledgerv1.BulkAddTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	inputs := req.GetTransactions()
	txs := make([]domain.Transaction, 0, len(inputs))
	// origIndex[i] — исходный (нулевой) индекс i-го валидного элемента.
	origIndex := make([]int, 0, len(inputs))
	parseErrors := make([]usecase.ImportError, 0)

	for i, input := range inputs {
		tx, err := transactionFromProto(input)
		if err != nil {
			parseErrors = append(parseErrors, usecase.ImportError{Index: i + 1, Message: err.Error()})
			continue
		}
		txs = append(txs, tx)
		origIndex = append(origIndex, i)
	}

	result, err := s.service.BulkAddTransactions(ctx, txs, int(req.GetWorkers()))
	if err != nil {
		return nil, MapError(err)
	}

	// Пересчитываем индексы ошибок в исходную нумерацию запроса.
	for i := range result.Errors {
		idx := result.Errors[i].Index - 1
		if idx >= 0 && idx < len(origIndex) {
			result.Errors[i].Index = origIndex[idx] + 1
		}
	}
	result.Errors = append(result.Errors, parseErrors...)
	sort.Slice(result.Errors, func(i, j int) bool { return result.Errors[i].Index < result.Errors[j].Index })

	return importResultToProto(result), nil
}

// ImportTransactions добавляет несколько транзакций за один вызов.
func (s *Server) ImportTransactions(ctx context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	txs := make([]domain.Transaction, 0, len(req.GetTransactions()))
	for _, input := range req.GetTransactions() {
		tx, err := transactionFromProto(input)
		if err != nil {
			return nil, MapError(err)
		}
		txs = append(txs, tx)
	}

	result, err := s.service.ImportTransactions(ctx, txs)
	if err != nil {
		return nil, MapError(err)
	}
	return importResultToProto(result), nil
}

// ImportTransactionsCSV импортирует транзакции из CSV.
func (s *Server) ImportTransactionsCSV(ctx context.Context, req *ledgerv1.ImportTransactionsCSVRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	result, err := s.service.ImportTransactionsCSV(ctx, req.GetData())
	if err != nil {
		return nil, MapError(err)
	}
	return importResultToProto(result), nil
}

// ExportTransactionsCSV выгружает транзакции в CSV.
func (s *Server) ExportTransactionsCSV(ctx context.Context, _ *ledgerv1.ExportTransactionsCSVRequest) (*ledgerv1.ExportTransactionsCSVResponse, error) {
	data, err := s.service.ExportTransactionsCSV(ctx)
	if err != nil {
		return nil, MapError(err)
	}
	return &ledgerv1.ExportTransactionsCSVResponse{Data: data}, nil
}

// MapError преобразует доменную ошибку в канонический gRPC status code:
//   - ошибки валидации -> InvalidArgument;
//   - превышение бюджета -> FailedPrecondition;
//   - прочие ошибки (БД и т.п.) -> Internal.
func MapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, domain.ErrBudgetExceeded.Error())
	case errors.Is(err, domain.ErrInvalidAmount),
		errors.Is(err, domain.ErrEmptyCategory),
		errors.Is(err, domain.ErrInvalidLimit),
		errors.Is(err, domain.ErrInvalidDate),
		errors.Is(err, domain.ErrInvalidDateRange):
		return status.Error(codes.InvalidArgument, err.Error())
	default:
		log.Printf("ledger internal error: %v", err)
		return status.Error(codes.Internal, "internal server error")
	}
}
