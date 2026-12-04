package auth_test

import (
	"testing"
	"time"

	"s7-go-course-final/services/gateway/internal/auth"
)

func TestAuthenticateAndIssueToken(t *testing.T) {
	t.Parallel()

	manager := auth.NewManager(auth.Config{
		Secret:   "secret",
		User:     "admin",
		Password: "password",
		TTL:      time.Hour,
	})

	if !manager.Authenticate("admin", "password") {
		t.Error("ожидалась успешная аутентификация")
	}
	if manager.Authenticate("admin", "wrong") {
		t.Error("неверный пароль не должен проходить аутентификацию")
	}

	token, err := manager.IssueToken("admin")
	if err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}

	claims, err := manager.ParseToken(token)
	if err != nil {
		t.Fatalf("ParseToken() error = %v", err)
	}
	if claims.Username != "admin" {
		t.Errorf("username = %q, ожидалось 'admin'", claims.Username)
	}
}

func TestParseTokenRejectsInvalid(t *testing.T) {
	t.Parallel()

	manager := auth.NewManager(auth.Config{Secret: "secret", User: "admin", Password: "password", TTL: time.Hour})
	other := auth.NewManager(auth.Config{Secret: "other-secret", User: "admin", Password: "password", TTL: time.Hour})

	token, err := manager.IssueToken("admin")
	if err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}

	if _, err := manager.ParseToken("not-a-token"); err == nil {
		t.Error("ожидалась ошибка для невалидного токена")
	}
	if _, err := other.ParseToken(token); err == nil {
		t.Error("токен с другим секретом не должен проходить проверку")
	}
}

func TestParseTokenRejectsExpired(t *testing.T) {
	t.Parallel()

	manager := auth.NewManager(auth.Config{Secret: "secret", User: "admin", Password: "password", TTL: time.Millisecond})
	token, err := manager.IssueToken("admin")
	if err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}

	time.Sleep(5 * time.Millisecond)

	if _, err := manager.ParseToken(token); err == nil {
		t.Error("просроченный токен не должен проходить проверку")
	}
}

// TestConfigFromEnv проверяет чтение конфигурации из окружения: значения по
// умолчанию, переопределение и откат к умолчанию при некорректном JWT_TTL.
func TestConfigFromEnv(t *testing.T) {
	// Не t.Parallel(): тест меняет переменные окружения процесса.
	tests := []struct {
		name     string
		env      map[string]string
		wantTTL  time.Duration
		wantUser string
		wantPass string
	}{
		{
			name:     "значения по умолчанию",
			env:      map[string]string{},
			wantTTL:  24 * time.Hour,
			wantUser: "admin",
			wantPass: "admin",
		},
		{
			name:     "переопределение из окружения",
			env:      map[string]string{"JWT_TTL": "90m", "AUTH_USER": "student", "AUTH_PASSWORD": "qwerty"},
			wantTTL:  90 * time.Minute,
			wantUser: "student",
			wantPass: "qwerty",
		},
		{
			name:     "некорректный TTL игнорируется",
			env:      map[string]string{"JWT_TTL": "сутки"},
			wantTTL:  24 * time.Hour,
			wantUser: "admin",
			wantPass: "admin",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, key := range []string{"JWT_TTL", "AUTH_USER", "AUTH_PASSWORD"} {
				t.Setenv(key, "")
			}
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			cfg := auth.ConfigFromEnv()
			if cfg.TTL != tt.wantTTL {
				t.Errorf("TTL = %v, ожидалось %v", cfg.TTL, tt.wantTTL)
			}
			if cfg.User != tt.wantUser {
				t.Errorf("User = %q, ожидалось %q", cfg.User, tt.wantUser)
			}
			if cfg.Password != tt.wantPass {
				t.Errorf("Password = %q, ожидалось %q", cfg.Password, tt.wantPass)
			}
			if cfg.Secret == "" {
				t.Error("Secret не должен быть пустым")
			}
		})
	}
}

// TestNewManagerFromEnv проверяет, что менеджер, созданный из окружения,
// действительно аутентифицирует пользователя из этих переменных.
func TestNewManagerFromEnv(t *testing.T) {
	t.Setenv("JWT_SECRET", "env-secret")
	t.Setenv("AUTH_USER", "student")
	t.Setenv("AUTH_PASSWORD", "qwerty")

	manager := auth.NewManagerFromEnv()
	if !manager.Authenticate("student", "qwerty") {
		t.Error("менеджер из окружения должен аутентифицировать student/qwerty")
	}

	token, err := manager.IssueToken("student")
	if err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}
	claims, err := manager.ParseToken(token)
	if err != nil {
		t.Fatalf("ParseToken() error = %v", err)
	}
	if claims.Username != "student" {
		t.Errorf("username = %q, ожидалось 'student'", claims.Username)
	}
}
