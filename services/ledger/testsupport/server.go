// Package testsupport содержит вспомогательный код для тестов: поднимает
// in-process gRPC-сервер Ledger (bufconn) поверх in-memory хранилища.
//
// Пакет существует, чтобы HTTP-тесты Gateway и gRPC-тесты Ledger могли
// использовать полноценный сервер без PostgreSQL, Redis и Docker. Он не
// импортируется основными бинарниками сервисов.
package testsupport

import (
	"context"
	"net"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	ledgerv1 "s7-go-course-final/gen/ledger/v1"
	"s7-go-course-final/services/ledger/internal/repository/memory"
	grpctransport "s7-go-course-final/services/ledger/internal/transport/grpc"
	"s7-go-course-final/services/ledger/internal/usecase"
)

// bufSize — размер буфера bufconn.
const bufSize = 1024 * 1024

// NewLedgerClient поднимает gRPC-сервер Ledger на bufconn и возвращает
// подключённый клиент. Сервер и соединение закрываются при завершении теста.
func NewLedgerClient(t *testing.T) ledgerv1.LedgerClient {
	t.Helper()

	listener := bufconn.Listen(bufSize)
	server := grpc.NewServer()
	ledgerv1.RegisterLedgerServer(server, grpctransport.NewServer(usecase.New(memory.New(), nil)))

	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("failed to create Ledger gRPC client: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return ledgerv1.NewLedgerClient(conn)
}

// NewGRPCConn поднимает gRPC-сервер Ledger на bufconn и возвращает готовое
// соединение (например, для клиента Gateway).
func NewGRPCConn(t *testing.T) *grpc.ClientConn {
	t.Helper()

	listener := bufconn.Listen(bufSize)
	server := grpc.NewServer()
	ledgerv1.RegisterLedgerServer(server, grpctransport.NewServer(usecase.New(memory.New(), nil)))

	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("failed to create Ledger gRPC connection: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return conn
}

// StartTCPServer поднимает gRPC-сервер Ledger на реальном TCP-порту localhost
// и возвращает адрес (host:port). Используется в сквозных тестах Gateway.
func StartTCPServer(t *testing.T) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on TCP: %v", err)
	}

	server := grpc.NewServer()
	ledgerv1.RegisterLedgerServer(server, grpctransport.NewServer(usecase.New(memory.New(), nil)))
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(server.GracefulStop)

	return listener.Addr().String()
}
