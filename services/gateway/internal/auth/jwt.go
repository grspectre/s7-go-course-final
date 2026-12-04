// Package auth отвечает за выдачу и валидацию JWT (HS256) для HTTP API Gateway.
//
// Секрет подписи и учётные данные читаются из переменных окружения
// JWT_SECRET, AUTH_USER и AUTH_PASSWORD. Gateway также умеет самостоятельно
// выдавать токены по эндпоинту POST /api/auth/login, поэтому отдельный
// сервис Auth не требуется (минимум дублирования и лишних сетевых вызовов).
package auth

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Ошибки авторизации.
var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidToken       = errors.New("invalid token")
)

// Claims — полезная нагрузка JWT.
type Claims struct {
	Username string `json:"username"`
	jwt.RegisteredClaims
}

// Manager выдаёт и проверяет JWT, а также сверяет учётные данные.
type Manager struct {
	secret   []byte
	user     string
	password string
	ttl      time.Duration
}

// Config — конфигурация авторизации.
type Config struct {
	Secret   string
	User     string
	Password string
	TTL      time.Duration
}

// ConfigFromEnv читает конфигурацию из переменных окружения.
func ConfigFromEnv() Config {
	ttl := 24 * time.Hour
	if raw := os.Getenv("JWT_TTL"); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil {
			ttl = parsed
		}
	}
	return Config{
		Secret:   getenv("JWT_SECRET", "change-me-in-production"),
		User:     getenv("AUTH_USER", "admin"),
		Password: getenv("AUTH_PASSWORD", "admin"),
		TTL:      ttl,
	}
}

// NewManager создаёт менеджер авторизации.
func NewManager(cfg Config) *Manager {
	if cfg.TTL <= 0 {
		cfg.TTL = 24 * time.Hour
	}
	return &Manager{
		secret:   []byte(cfg.Secret),
		user:     cfg.User,
		password: cfg.Password,
		ttl:      cfg.TTL,
	}
}

// NewManagerFromEnv создаёт менеджер из переменных окружения.
func NewManagerFromEnv() *Manager {
	return NewManager(ConfigFromEnv())
}

// Authenticate проверяет пару логин/пароль.
func (m *Manager) Authenticate(username, password string) bool {
	return username == m.user && password == m.password
}

// IssueToken выпускает подписанный HS256 токен для пользователя.
func (m *Manager) IssueToken(username string) (string, error) {
	now := time.Now()
	claims := Claims{
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   username,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(m.ttl)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("failed to sign token: %w", err)
	}
	return signed, nil
}

// ParseToken проверяет подпись и срок действия токена.
func (m *Manager) ParseToken(raw string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return m.secret, nil
	})
	if err != nil || !token.Valid {
		return nil, ErrInvalidToken
	}
	return claims, nil
}

// getenv возвращает значение переменной окружения или значение по умолчанию.
func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
