package http

import (
	"errors"
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestMapGRPCError проверяет маппинг всех кодов gRPC в HTTP-статусы.
// Это ключевая часть контракта Gateway: клиент должен получать осмысленный
// HTTP-код и единый JSON-формат ошибки на любую ошибку Ledger.
func TestMapGRPCError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{
			name:       "InvalidArgument -> 400 с текстом ошибки",
			err:        status.Error(codes.InvalidArgument, "некорректная сумма"),
			wantStatus: http.StatusBadRequest,
			wantMsg:    "некорректная сумма",
		},
		{
			name:       "Unauthenticated -> 401",
			err:        status.Error(codes.Unauthenticated, "token is invalid"),
			wantStatus: http.StatusUnauthorized,
			wantMsg:    errUnauthorized,
		},
		{
			name:       "FailedPrecondition -> 409 budget exceeded",
			err:        status.Error(codes.FailedPrecondition, "budget exceeded"),
			wantStatus: http.StatusConflict,
			wantMsg:    errBudgetExceeded,
		},
		{
			name:       "NotFound -> 404",
			err:        status.Error(codes.NotFound, "missing"),
			wantStatus: http.StatusNotFound,
			wantMsg:    errNotFound,
		},
		{
			name:       "Canceled -> 504",
			err:        status.Error(codes.Canceled, "client disconnected"),
			wantStatus: http.StatusGatewayTimeout,
			wantMsg:    errInternal,
		},
		{
			name:       "DeadlineExceeded -> 504",
			err:        status.Error(codes.DeadlineExceeded, "timeout"),
			wantStatus: http.StatusGatewayTimeout,
			wantMsg:    errInternal,
		},
		{
			name:       "Internal -> 500 без утечки деталей",
			err:        status.Error(codes.Internal, "pgx: connection reset"),
			wantStatus: http.StatusInternalServerError,
			wantMsg:    errInternal,
		},
		{
			name:       "не gRPC-ошибка -> 500",
			err:        errors.New("boom"),
			wantStatus: http.StatusInternalServerError,
			wantMsg:    errInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotStatus, gotMsg := mapGRPCError(tt.err)
			if gotStatus != tt.wantStatus {
				t.Errorf("статус = %d, ожидался %d", gotStatus, tt.wantStatus)
			}
			if gotMsg != tt.wantMsg {
				t.Errorf("сообщение = %q, ожидалось %q", gotMsg, tt.wantMsg)
			}
		})
	}
}
