// Command ledger запускает бизнес-сервис «Система аналитики личных трат».
//
// Сервис работает с PostgreSQL (хранилище) и Redis (TTL-кэш отчётов и
// бюджетов) и предоставляет внешним клиентам gRPC API (контракт
// proto/ledger/v1/ledger.proto). HTTP-доступ реализует отдельный Gateway.
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"

	ledgerv1 "s7-go-course-final/gen/ledger/v1"
	"s7-go-course-final/services/ledger/internal/cache"
	rediscache "s7-go-course-final/services/ledger/internal/cache/redis"
	"s7-go-course-final/services/ledger/internal/repository/postgres"
	grpctransport "s7-go-course-final/services/ledger/internal/transport/grpc"
	"s7-go-course-final/services/ledger/internal/usecase"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	addr := getenv("LEDGER_GRPC_PORT", "50051")
	listenAddr := ":" + addr
	if value := os.Getenv("LEDGER_GRPC_LISTEN_ADDR"); value != "" {
		listenAddr = value
	}

	database, err := postgres.Open(ctx)
	if err != nil {
		log.Fatalf("failed to connect to PostgreSQL: %v", err)
	}
	defer func() {
		if err := database.Close(); err != nil {
			log.Printf("failed to close PostgreSQL: %v", err)
		}
	}()
	log.Printf("Connected to PostgreSQL")

	repo := postgres.New(database)

	// Redis необязателен: если он недоступен, сервис работает без кэша.
	var cacheAdapter cache.Cache
	cachePtr, err := rediscache.NewFromEnv(ctx)
	if err != nil {
		log.Printf("Redis unavailable, caching disabled: %v", err)
	} else {
		cacheAdapter = cachePtr
		defer func() {
			if err := cachePtr.Close(); err != nil {
				log.Printf("failed to close Redis: %v", err)
			}
		}()
		log.Printf("Connected to Redis")
	}

	service := usecase.New(repo, cacheAdapter)

	listener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Fatalf("failed to listen on %s: %v", listenAddr, err)
	}

	server := grpc.NewServer()
	ledgerv1.RegisterLedgerServer(server, grpctransport.NewServer(service))

	go func() {
		log.Printf("Ledger gRPC server started on %s", listenAddr)
		if err := server.Serve(listener); err != nil {
			log.Printf("gRPC server stopped: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("Shutting down Ledger gRPC server...")

	stopped := make(chan struct{})
	go func() {
		server.GracefulStop()
		close(stopped)
	}()

	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		log.Printf("Graceful stop timed out, forcing shutdown")
		server.Stop()
	}

	if err := ctx.Err(); err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("context finished with error: %v", err)
	}
	log.Printf("Ledger service stopped")
}

// getenv возвращает значение переменной окружения или значение по умолчанию.
func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
