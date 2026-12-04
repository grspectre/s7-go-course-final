// Command gateway запускает HTTP-шлюз «Системы аналитики личных трат».
//
// Gateway не работает с базой данных напрямую: он транслирует HTTP-запросы
// в gRPC-сервис Ledger, проверяет JWT и отдаёт ответы в едином JSON-формате.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"s7-go-course-final/services/gateway/internal/auth"
	grpcclient "s7-go-course-final/services/gateway/internal/client/grpc"
	httptransport "s7-go-course-final/services/gateway/internal/transport/http"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	port := getenv("GATEWAY_PORT", getenv("PORT", "8080"))
	addr := ":" + port
	ledgerAddr := getenv("LEDGER_GRPC_ADDR", "localhost:50051")

	client, err := dialWithRetry(ctx, ledgerAddr)
	if err != nil {
		log.Fatalf("failed to connect to Ledger: %v", err)
	}
	defer func() {
		if err := client.Close(); err != nil {
			log.Printf("failed to close Ledger client: %v", err)
		}
	}()

	manager := auth.NewManagerFromEnv()
	handler := httptransport.New(client, manager).Handler()

	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Gateway service started on http://localhost%s", addr)
		log.Printf("Endpoints: GET /ping, POST /api/auth/login, /api/budgets, /api/transactions, /api/reports/summary")
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("gateway server failed to start: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("Shutting down Gateway HTTP server...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("gateway shutdown error: %v", err)
	}
	log.Printf("Gateway service stopped")
}

// getenv возвращает значение переменной окружения или значение по умолчанию.
func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// dialWithRetry пытается подключиться к Ledger, повторяя попытки до 30 секунд.
// Это упрощает запуск в docker-compose, где Ledger стартует одновременно с Gateway.
func dialWithRetry(ctx context.Context, addr string) (*grpcclient.Client, error) {
	const (
		attempts = 15
		delay    = 2 * time.Second
	)

	var lastErr error
	for i := 1; i <= attempts; i++ {
		client, err := grpcclient.Dial(ctx, addr)
		if err == nil {
			return client, nil
		}
		lastErr = err
		log.Printf("Ledger connection attempt %d/%d failed: %v", i, attempts, err)

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
	return nil, lastErr
}
