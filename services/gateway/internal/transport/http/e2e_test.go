package http_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"s7-go-course-final/services/gateway/internal/auth"
	grpcclient "s7-go-course-final/services/gateway/internal/client/grpc"
	httptransport "s7-go-course-final/services/gateway/internal/transport/http"
	"s7-go-course-final/services/ledger/testsupport"
)

// TestEndToEnd проверяет всю цепочку HTTP -> gRPC -> usecase -> хранилище
// через реальные TCP-соединения (без bufconn).
func TestEndToEnd(t *testing.T) {
	// 1. Реальный gRPC-сервер Ledger на TCP.
	grpcAddr := testsupport.StartTCPServer(t)

	// 2. Gateway подключается к Ledger по сети.
	conn, err := grpc.NewClient(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("failed to dial Ledger: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	manager := auth.NewManager(auth.Config{Secret: "e2e-secret", User: "admin", Password: "secret", TTL: time.Hour})
	handler := httptransport.New(grpcclient.NewFromConn(conn), manager).Handler()

	// Слушаем заранее и отдаём серверу готовый listener: иначе первый запрос
	// может прийти раньше, чем ListenAndServe успеет занять порт (флейки).
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen for HTTP: %v", err)
	}
	httpAddr := listener.Addr().String()
	httpServer := &http.Server{Handler: handler}
	go func() { _ = httpServer.Serve(listener) }()
	t.Cleanup(func() { _ = httpServer.Close() })

	base := "http://" + httpAddr

	// 3. Публичный ping.
	resp, err := http.Get(base + "/ping")
	if err != nil {
		t.Fatalf("ping failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ping status = %d", resp.StatusCode)
	}

	// 4. Логин и получение JWT.
	loginBody, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret"})
	resp, err = http.Post(base+"/api/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}
	var login struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&login)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || login.Token == "" {
		t.Fatalf("login status = %d, token = %q", resp.StatusCode, login.Token)
	}

	do := func(method, path, body string) (int, string) {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = bytes.NewReader([]byte(body))
		}
		req, _ := http.NewRequest(method, base+path, reader)
		req.Header.Set("Authorization", "Bearer "+login.Token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}

	// 5. Без токена защищённый эндпоинт недоступен.
	res, err := http.Get(base + "/api/budgets")
	if err != nil {
		t.Fatalf("unauthorized request failed: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/budgets без токена = %d, ожидался 401", res.StatusCode)
	}

	// 6. Бюджет, транзакция, превышение лимита.
	if code, body := do(http.MethodPost, "/api/budgets", `{"category":"еда","limit":5000}`); code != http.StatusCreated {
		t.Fatalf("create budget = %d (%s)", code, body)
	}
	if code, body := do(http.MethodPost, "/api/transactions", `{"amount":1500.5,"category":"еда","description":"Супермаркет","date":"2026-05-01"}`); code != http.StatusCreated {
		t.Fatalf("create transaction = %d (%s)", code, body)
	}
	if code, body := do(http.MethodPost, "/api/transactions", `{"amount":4000,"category":"еда"}`); code != http.StatusConflict {
		t.Fatalf("превышение бюджета = %d (%q), ожидался 409", code, body)
	}

	// 7. Сводный отчёт.
	code, body := do(http.MethodGet, "/api/reports/summary?from=2026-05-01&to=2026-05-31", "")
	if code != http.StatusOK {
		t.Fatalf("report = %d (%s)", code, body)
	}
	if !bytes.Contains([]byte(body), []byte(`"total":1500.5`)) {
		t.Errorf("неожиданный отчёт: %s", body)
	}

	// 8. CSV-экспорт.
	code, body = do(http.MethodGet, "/api/transactions/export", "")
	if code != http.StatusOK || !bytes.Contains([]byte(body), []byte("date,category,amount,description")) {
		t.Fatalf("export = %d (%s)", code, body)
	}
}
