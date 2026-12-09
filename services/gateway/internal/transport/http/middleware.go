package http

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"s7-go-course-final/services/gateway/internal/auth"
)

// Middleware — функция, оборачивающая http.Handler дополнительным поведением.
type Middleware func(http.Handler) http.Handler

// Chain применяет middleware к handler в порядке перечисления:
// Chain(h, A, B) эквивалентен A(B(h)).
func Chain(handler http.Handler, middlewares ...Middleware) http.Handler {
	for i := len(middlewares) - 1; i >= 0; i-- {
		handler = middlewares[i](handler)
	}
	return handler
}

// ContentTypeJSON проставляет Content-Type: application/json; charset=utf-8.
// Для ответов, уже задавших свой тип (например CSV), заголовок не меняется.
// Для статики документации Swagger (/swagger/ и /openapi.yaml) дефолтный JSON не применяется.
func ContentTypeJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/swagger") || r.URL.Path == "/openapi.yaml" {
			next.ServeHTTP(w, r)
			return
		}
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
		}
		next.ServeHTTP(w, r)
	})
}

// Logging логирует HTTP-метод, путь и длительность обработки запроса.
func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}

// contextKey — приватный тип ключа контекста.
type contextKey string

// usernameContextKey — ключ имени пользователя в контексте запроса.
const usernameContextKey contextKey = "username"

// JWTAuth проверяет заголовок Authorization: Bearer <token>.
// При отсутствии/невалидности токена возвращает 401 Unauthorized.
func JWTAuth(manager *auth.Manager) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := strings.TrimSpace(r.Header.Get("Authorization"))
			if header == "" {
				writeError(w, http.StatusUnauthorized, errUnauthorized)
				return
			}

			parts := strings.SplitN(header, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
				writeError(w, http.StatusUnauthorized, errUnauthorized)
				return
			}

			claims, err := manager.ParseToken(strings.TrimSpace(parts[1]))
			if err != nil {
				writeError(w, http.StatusUnauthorized, errUnauthorized)
				return
			}

			ctx := context.WithValue(r.Context(), usernameContextKey, claims.Username)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
