package http

import (
	"log"
	"net/http"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Тексты ошибок единого формата ответа.
const (
	errBudgetExceeded   = "budget exceeded"
	errInternal         = "internal server error"
	errNotFound         = "not found"
	errMethodNotAllowed = "method not allowed"
	errUnauthorized     = "unauthorized"
)

// mapGRPCError преобразует ошибку gRPC в HTTP-статус и текст ответа:
//   - InvalidArgument -> 400;
//   - Unauthenticated -> 401;
//   - FailedPrecondition -> 409 (budget exceeded);
//   - NotFound -> 404;
//   - прочие -> 500.
func mapGRPCError(err error) (int, string) {
	st, ok := status.FromError(err)
	if !ok {
		log.Printf("gateway internal error: %v", err)
		return http.StatusInternalServerError, errInternal
	}

	switch st.Code() {
	case codes.InvalidArgument:
		return http.StatusBadRequest, st.Message()
	case codes.Unauthenticated:
		return http.StatusUnauthorized, errUnauthorized
	case codes.FailedPrecondition:
		return http.StatusConflict, errBudgetExceeded
	case codes.NotFound:
		return http.StatusNotFound, errNotFound
	case codes.Canceled, codes.DeadlineExceeded:
		log.Printf("ledger request failed: %v", err)
		return http.StatusGatewayTimeout, errInternal
	default:
		log.Printf("ledger request failed: %v", err)
		return http.StatusInternalServerError, errInternal
	}
}

// writeGRPCError отправляет ошибку, полученную от Ledger.
func writeGRPCError(w http.ResponseWriter, err error) {
	code, message := mapGRPCError(err)
	writeError(w, code, message)
}
