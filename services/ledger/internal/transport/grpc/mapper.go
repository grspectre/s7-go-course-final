package grpc

import (
	ledgerv1 "s7-go-course-final/gen/ledger/v1"
	"s7-go-course-final/services/ledger/internal/domain"
	"s7-go-course-final/services/ledger/internal/usecase"
)

// budgetFromProto конвертирует protobuf-бюджет в доменную модель.
func budgetFromProto(b *ledgerv1.Budget) domain.Budget {
	return domain.Budget{
		Category: b.GetCategory(),
		Limit:    b.GetLimit(),
		Period:   b.GetPeriod(),
	}
}

// budgetToProto конвертирует доменный бюджет в protobuf.
func budgetToProto(b domain.Budget) *ledgerv1.Budget {
	return &ledgerv1.Budget{
		Category: b.Category,
		Limit:    b.Limit,
		Period:   b.Period,
	}
}

// transactionFromProto конвертирует protobuf-транзакцию в доменную модель.
func transactionFromProto(tx *ledgerv1.TransactionInput) (domain.Transaction, error) {
	date, err := domain.ParseDate(tx.GetDate())
	if err != nil {
		return domain.Transaction{}, err
	}
	return domain.Transaction{
		Amount:      tx.GetAmount(),
		Category:    tx.GetCategory(),
		Description: tx.GetDescription(),
		Date:        date,
	}, nil
}

// transactionToProto конвертирует доменную транзакцию в protobuf.
func transactionToProto(tx domain.Transaction) *ledgerv1.Transaction {
	return &ledgerv1.Transaction{
		Id:          tx.ID,
		Amount:      tx.Amount,
		Category:    tx.Category,
		Description: tx.Description,
		Date:        tx.Date.Format("2006-01-02"),
	}
}

// categoryTotalToProto конвертирует агрегат категории в protobuf.
func categoryTotalToProto(item domain.ReportCategory) *ledgerv1.CategoryTotal {
	return &ledgerv1.CategoryTotal{
		Category:           item.Category,
		Total:              item.Total,
		Limit:              item.Limit,
		BudgetUsagePercent: item.BudgetUsagePercent,
		OverBudget:         item.OverBudget,
	}
}

// importResultToProto конвертирует результат импорта в protobuf.
func importResultToProto(result usecase.ImportResult) *ledgerv1.ImportTransactionsResponse {
	imported := make([]*ledgerv1.Transaction, 0, len(result.Imported))
	for _, tx := range result.Imported {
		imported = append(imported, transactionToProto(tx))
	}

	errs := make([]*ledgerv1.ImportError, 0, len(result.Errors))
	for _, item := range result.Errors {
		errs = append(errs, &ledgerv1.ImportError{
			Index:   int32(item.Index),
			Message: item.Message,
		})
	}

	return &ledgerv1.ImportTransactionsResponse{
		Imported:      imported,
		Errors:        errs,
		ImportedCount: int32(len(imported)),
		FailedCount:   int32(len(errs)),
	}
}
