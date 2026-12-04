package domain_test

import (
	"errors"
	"testing"
	"time"

	"s7-go-course-final/services/ledger/internal/domain"
)

func TestTransactionValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		tx      domain.Transaction
		wantErr error
	}{
		{
			name:    "валидная транзакция с датой",
			tx:      domain.Transaction{Amount: 100.50, Category: "еда", Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
			wantErr: nil,
		},
		{
			name:    "валидная транзакция без даты",
			tx:      domain.Transaction{Amount: 50.0, Category: "транспорт"},
			wantErr: nil,
		},
		{
			name:    "ошибка: нулевая сумма",
			tx:      domain.Transaction{Amount: 0, Category: "еда"},
			wantErr: domain.ErrInvalidAmount,
		},
		{
			name:    "ошибка: отрицательная сумма",
			tx:      domain.Transaction{Amount: -15.0, Category: "еда"},
			wantErr: domain.ErrInvalidAmount,
		},
		{
			name:    "ошибка: пустая категория",
			tx:      domain.Transaction{Amount: 100.0, Category: ""},
			wantErr: domain.ErrEmptyCategory,
		},
		{
			name:    "ошибка: категория только из пробелов",
			tx:      domain.Transaction{Amount: 100.0, Category: "   \t\n"},
			wantErr: domain.ErrEmptyCategory,
		},
		{
			name:    "ошибка: год раньше 1970",
			tx:      domain.Transaction{Amount: 100.0, Category: "еда", Date: time.Date(1969, 12, 31, 23, 59, 59, 0, time.UTC)},
			wantErr: domain.ErrInvalidDate,
		},
		{
			name:    "ошибка: год позже 2100",
			tx:      domain.Transaction{Amount: 100.0, Category: "еда", Date: time.Date(2101, 1, 1, 0, 0, 0, 0, time.UTC)},
			wantErr: domain.ErrInvalidDate,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.tx.Validate(); !errors.Is(err, tt.wantErr) {
				t.Errorf("Validate() error = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}

func TestBudgetValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		b       domain.Budget
		wantErr error
	}{
		{name: "валидный бюджет", b: domain.Budget{Category: "еда", Limit: 1000.0}, wantErr: nil},
		{name: "ошибка: пустая категория", b: domain.Budget{Category: "", Limit: 500.0}, wantErr: domain.ErrEmptyCategory},
		{name: "ошибка: категория из пробелов", b: domain.Budget{Category: "   ", Limit: 500.0}, wantErr: domain.ErrEmptyCategory},
		{name: "ошибка: нулевой лимит", b: domain.Budget{Category: "спорт", Limit: 0}, wantErr: domain.ErrInvalidLimit},
		{name: "ошибка: отрицательный лимит", b: domain.Budget{Category: "спорт", Limit: -100.0}, wantErr: domain.ErrInvalidLimit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.b.Validate(); !errors.Is(err, tt.wantErr) {
				t.Errorf("Validate() error = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}

func TestCheckValidPolymorphism(t *testing.T) {
	t.Parallel()

	validables := []struct {
		name    string
		v       domain.Validatable
		wantErr error
	}{
		{name: "Transaction валидная", v: domain.Transaction{Amount: 200.0, Category: "книги"}, wantErr: nil},
		{name: "Transaction невалидная", v: domain.Transaction{Amount: -50.0, Category: "книги"}, wantErr: domain.ErrInvalidAmount},
		{name: "Budget валидный", v: domain.Budget{Category: "книги", Limit: 1500.0}, wantErr: nil},
		{name: "Budget невалидный", v: domain.Budget{Category: "книги", Limit: -100.0}, wantErr: domain.ErrInvalidLimit},
	}

	for _, tt := range validables {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := domain.CheckValid(tt.v); !errors.Is(err, tt.wantErr) {
				t.Errorf("CheckValid(%s) error = %v, wantErr = %v", tt.name, err, tt.wantErr)
			}
		})
	}
}

func TestNormalizeCategory(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want string
	}{
		{"  Еда ", "еда"},
		{"ТРАНСПОРТ", "транспорт"},
		{"   ", ""},
		{"книги", "книги"},
	}
	for _, tt := range tests {
		if got := domain.NormalizeCategory(tt.in); got != tt.want {
			t.Errorf("NormalizeCategory(%q) = %q, ожидалось %q", tt.in, got, tt.want)
		}
	}
}

func TestParseDate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    string
		wantErr  error
		wantZero bool
		wantDay  int
	}{
		{name: "пустая строка", input: "", wantZero: true},
		{name: "формат YYYY-MM-DD", input: "2026-05-01", wantDay: 1},
		{name: "формат RFC3339", input: "2026-05-01T12:30:00Z", wantDay: 1},
		{name: "некорректная строка", input: "01.05.2026", wantErr: domain.ErrInvalidDate},
		{name: "год до 1970", input: "1800-01-01", wantErr: domain.ErrInvalidDate},
		{name: "год после 2100", input: "2101-01-01", wantErr: domain.ErrInvalidDate},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := domain.ParseDate(tt.input)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ParseDate(%q) error = %v, ожидалось %v", tt.input, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseDate(%q) error = %v", tt.input, err)
			}
			if tt.wantZero && !got.IsZero() {
				t.Errorf("ожидалось нулевое время, получено %v", got)
			}
			if !tt.wantZero && got.Day() != tt.wantDay {
				t.Errorf("день = %d, ожидался %d", got.Day(), tt.wantDay)
			}
		})
	}
}

func TestBudgetExceededErrorIs(t *testing.T) {
	t.Parallel()

	err := domain.NewBudgetExceeded("еда", 5000, 3000, 2500)
	if !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("errors.Is(err, ErrBudgetExceeded) = false, err = %v", err)
	}

	var detailed *domain.BudgetExceededError
	if !errors.As(err, &detailed) {
		t.Fatalf("errors.As(*BudgetExceededError) = false, err = %v", err)
	}
	if detailed.Limit != 5000 || detailed.Current != 3000 || detailed.Amount != 2500 {
		t.Errorf("неверные данные ошибки: %+v", detailed)
	}
}
