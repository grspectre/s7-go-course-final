// Package grpc реализует gRPC-клиент Gateway к сервису Ledger.
//
// Gateway не имеет доступа к базе данных: все операции выполняются в Ledger,
// а клиент лишь транслирует вызовы и возвращает protobuf-сообщения.
package grpc

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	ledgerv1 "s7-go-course-final/gen/ledger/v1"
)

// Client — обёртка над сгенерированным gRPC-клиентом Ledger.
type Client struct {
	conn   *grpc.ClientConn
	client ledgerv1.LedgerClient
}

// Dial подключается к Ledger по адресу (например, "ledger:50051").
func Dial(ctx context.Context, addr string) (*Client, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("failed to create Ledger gRPC client: %w", err)
	}

	// Проверяем доступность сервиса до начала обслуживания HTTP-трафика.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := ledgerv1.NewLedgerClient(conn).ListBudgets(pingCtx, &ledgerv1.ListBudgetsRequest{}); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("Ledger is unavailable at %s: %w", addr, err)
	}

	return NewFromConn(conn), nil
}

// NewFromConn создаёт клиент поверх готового соединения (используется в тестах).
func NewFromConn(conn *grpc.ClientConn) *Client {
	return &Client{conn: conn, client: ledgerv1.NewLedgerClient(conn)}
}

// Close закрывает соединение с Ledger.
func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// SetBudget создаёт или обновляет бюджет.
func (c *Client) SetBudget(ctx context.Context, budget *ledgerv1.Budget) (*ledgerv1.Budget, error) {
	resp, err := c.client.SetBudget(ctx, &ledgerv1.SetBudgetRequest{Budget: budget})
	if err != nil {
		return nil, err
	}
	return resp.GetBudget(), nil
}

// ListBudgets возвращает все бюджеты.
func (c *Client) ListBudgets(ctx context.Context) ([]*ledgerv1.Budget, error) {
	resp, err := c.client.ListBudgets(ctx, &ledgerv1.ListBudgetsRequest{})
	if err != nil {
		return nil, err
	}
	return resp.GetBudgets(), nil
}

// AddTransaction добавляет транзакцию.
func (c *Client) AddTransaction(ctx context.Context, tx *ledgerv1.TransactionInput) (*ledgerv1.Transaction, error) {
	resp, err := c.client.AddTransaction(ctx, &ledgerv1.AddTransactionRequest{Transaction: tx})
	if err != nil {
		return nil, err
	}
	return resp.GetTransaction(), nil
}

// ListTransactions возвращает все транзакции.
func (c *Client) ListTransactions(ctx context.Context) ([]*ledgerv1.Transaction, error) {
	resp, err := c.client.ListTransactions(ctx, &ledgerv1.ListTransactionsRequest{})
	if err != nil {
		return nil, err
	}
	return resp.GetTransactions(), nil
}

// GetReportSummary строит сводный отчёт за интервал.
func (c *Client) GetReportSummary(ctx context.Context, from, to string) (*ledgerv1.GetReportSummaryResponse, error) {
	return c.client.GetReportSummary(ctx, &ledgerv1.GetReportSummaryRequest{From: from, To: to})
}

// ImportTransactions добавляет несколько транзакций.
func (c *Client) ImportTransactions(ctx context.Context, txs []*ledgerv1.TransactionInput) (*ledgerv1.ImportTransactionsResponse, error) {
	return c.client.ImportTransactions(ctx, &ledgerv1.ImportTransactionsRequest{Transactions: txs})
}

// BulkAddTransactions добавляет пачку транзакций конкурентно (worker pool в Ledger).
func (c *Client) BulkAddTransactions(ctx context.Context, txs []*ledgerv1.TransactionInput, workers int) (*ledgerv1.ImportTransactionsResponse, error) {
	return c.client.BulkAddTransactions(ctx, &ledgerv1.BulkAddTransactionsRequest{
		Transactions: txs,
		Workers:      int32(workers),
	})
}

// ImportTransactionsCSV импортирует транзакции из CSV.
func (c *Client) ImportTransactionsCSV(ctx context.Context, data []byte) (*ledgerv1.ImportTransactionsResponse, error) {
	return c.client.ImportTransactionsCSV(ctx, &ledgerv1.ImportTransactionsCSVRequest{Data: data})
}

// ExportTransactionsCSV выгружает транзакции в CSV.
func (c *Client) ExportTransactionsCSV(ctx context.Context) ([]byte, error) {
	resp, err := c.client.ExportTransactionsCSV(ctx, &ledgerv1.ExportTransactionsCSVRequest{})
	if err != nil {
		return nil, err
	}
	return resp.GetData(), nil
}
