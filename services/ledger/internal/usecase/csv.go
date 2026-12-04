package usecase

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"s7-go-course-final/services/ledger/internal/domain"
)

// CSVHeader — заголовок CSV-файла импорта/экспорта.
var CSVHeader = []string{"date", "category", "amount", "description"}

// ExportTransactionsCSV выгружает все транзакции в CSV.
//
// Формат: date,category,amount,description. Даты — YYYY-MM-DD.
func (s *Service) ExportTransactionsCSV(ctx context.Context) ([]byte, error) {
	txs, err := s.ListTransactions(ctx)
	if err != nil {
		return nil, err
	}

	buf := new(bytes.Buffer)
	writer := csv.NewWriter(buf)
	if err := writer.Write(CSVHeader); err != nil {
		return nil, fmt.Errorf("failed to write CSV header: %w", err)
	}
	for _, tx := range txs {
		row := []string{
			tx.Date.Format(time.DateOnly),
			tx.Category,
			strconv.FormatFloat(tx.Amount, 'f', 2, 64),
			tx.Description,
		}
		if err := writer.Write(row); err != nil {
			return nil, fmt.Errorf("failed to write CSV row: %w", err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, fmt.Errorf("failed to flush CSV: %w", err)
	}
	return buf.Bytes(), nil
}

// ImportTransactionsCSV импортирует транзакции из CSV-потока.
//
// Ожидаемый формат: date,category,amount,description. Заголовок необязателен.
// Строки с ошибками не прерывают импорт, а попадают в ImportResult.Errors
// (index — номер строки данных, начиная с 1).
func (s *Service) ImportTransactionsCSV(ctx context.Context, data []byte) (ImportResult, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	records, err := reader.ReadAll()
	if err != nil {
		return ImportResult{}, fmt.Errorf("failed to read CSV: %w", err)
	}

	result := ImportResult{
		Imported: make([]domain.Transaction, 0, len(records)),
		Errors:   make([]ImportError, 0),
	}

	start := 0
	if len(records) > 0 && isCSVHeader(records[0]) {
		start = 1
	}

	for i := start; i < len(records); i++ {
		lineNo := i - start + 1
		tx, err := parseCSVRecord(records[i])
		if err != nil {
			result.Errors = append(result.Errors, ImportError{Index: lineNo, Message: err.Error()})
			continue
		}

		saved, err := s.addTransaction(ctx, tx)
		if err != nil {
			result.Errors = append(result.Errors, ImportError{Index: lineNo, Message: err.Error()})
			continue
		}
		result.Imported = append(result.Imported, saved)
	}

	s.invalidateReports(ctx)
	return result, nil
}

// isCSVHeader проверяет, является ли запись заголовком.
func isCSVHeader(record []string) bool {
	if len(record) == 0 {
		return false
	}
	value := strings.ToLower(strings.TrimSpace(record[0]))
	return value == "date" || value == "дата"
}

// parseCSVRecord разбирает одну строку CSV в доменную транзакцию.
func parseCSVRecord(record []string) (domain.Transaction, error) {
	if len(record) < 3 {
		return domain.Transaction{}, fmt.Errorf("недостаточно полей: ожидается date,category,amount[,description]")
	}

	date, err := domain.ParseDate(record[0])
	if err != nil {
		return domain.Transaction{}, err
	}

	amount, err := strconv.ParseFloat(strings.TrimSpace(record[2]), 64)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("некорректная сумма: %q", record[2])
	}

	tx := domain.Transaction{
		Date:     date,
		Category: record[1],
		Amount:   amount,
	}
	if len(record) > 3 {
		tx.Description = record[3]
	}
	if err := tx.Validate(); err != nil {
		return domain.Transaction{}, err
	}
	return tx, nil
}

// ImportFromReader — удобная обёртка для io.Reader (например, http.Request.Body).
func (s *Service) ImportFromReader(ctx context.Context, r io.Reader) (ImportResult, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return ImportResult{}, fmt.Errorf("failed to read CSV data: %w", err)
	}
	return s.ImportTransactionsCSV(ctx, data)
}
