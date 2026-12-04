// Package postgres реализует хранилище сервиса Ledger на PostgreSQL.
//
// Используется драйвер github.com/jackc/pgx/v5/stdlib поверх database/sql
// с настроенным пулом соединений. Пакет не содержит бизнес-логики: проверка
// лимита бюджета при вставке транзакции выполняется атомарно (в одной
// транзакции БД), чтобы исключить гонки между параллельными запросами.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	// Регистрирует драйвер "pgx" для database/sql.
	_ "github.com/jackc/pgx/v5/stdlib"

	"s7-go-course-final/services/ledger/internal/domain"
)

// Параметры пула соединений и проверки доступности БД.
const (
	maxOpenConns    = 10
	maxIdleConns    = 5
	connMaxLifetime = 30 * time.Minute
	pingTimeout     = 5 * time.Second
)

// Config — параметры подключения к PostgreSQL.
type Config struct {
	Host     string
	Port     string
	User     string
	Password string
	Name     string
	SSLMode  string
}

// ConfigFromEnv собирает конфигурацию из переменных окружения DB_*.
func ConfigFromEnv() Config {
	return Config{
		Host:     getenv("DB_HOST", "localhost"),
		Port:     getenv("DB_PORT", "5432"),
		User:     getenv("DB_USER", "postgres"),
		Password: getenv("DB_PASS", "postgres"),
		Name:     getenv("DB_NAME", "s7ledger"),
		SSLMode:  getenv("DB_SSLMODE", "disable"),
	}
}

// DSN возвращает строку подключения к PostgreSQL.
func (c Config) DSN() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.User, c.Password),
		Host:   c.Host + ":" + c.Port,
		Path:   "/" + c.Name,
	}
	q := u.Query()
	q.Set("sslmode", c.SSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}

// DSNFromEnv возвращает DATABASE_URL, если она задана, иначе собирает DSN
// из переменных DB_*.
func DSNFromEnv() string {
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return dsn
	}
	return ConfigFromEnv().DSN()
}

// Open открывает пул соединений с PostgreSQL, настраивает его и проверяет
// доступность БД через PingContext.
func Open(ctx context.Context) (*sql.DB, error) {
	dsn := DSNFromEnv()

	database, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	database.SetMaxOpenConns(maxOpenConns)
	database.SetMaxIdleConns(maxIdleConns)
	database.SetConnMaxLifetime(connMaxLifetime)

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	if err := database.PingContext(pingCtx); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("failed to ping PostgreSQL: %w", err)
	}

	return database, nil
}

// Repository — хранилище транзакций и бюджетов в PostgreSQL.
type Repository struct {
	db *sql.DB
}

// New создаёт репозиторий поверх готового пула соединений.
func New(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// DB возвращает нижележащий пул соединений.
func (r *Repository) DB() *sql.DB {
	return r.db
}

// Close закрывает пул соединений.
func (r *Repository) Close() error {
	if r.db == nil {
		return nil
	}
	return r.db.Close()
}

// SetBudget добавляет или обновляет бюджет (UPSERT по категории).
func (r *Repository) SetBudget(ctx context.Context, b domain.Budget) error {
	const query = `INSERT INTO budgets(category, limit_amount)
VALUES($1, $2)
ON CONFLICT(category) DO UPDATE SET limit_amount = EXCLUDED.limit_amount`
	if _, err := r.db.ExecContext(ctx, query, b.Category, b.Limit); err != nil {
		return fmt.Errorf("failed to set budget for %q: %w", b.Category, err)
	}
	return nil
}

// ListBudgets возвращает все бюджеты, отсортированные по категории.
// Пустой результат — не-nil срез.
func (r *Repository) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	const query = `SELECT category, limit_amount FROM budgets ORDER BY category`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to list budgets: %w", err)
	}
	defer rows.Close()

	result := make([]domain.Budget, 0)
	for rows.Next() {
		var b domain.Budget
		if err := rows.Scan(&b.Category, &b.Limit); err != nil {
			return nil, fmt.Errorf("failed to scan budget: %w", err)
		}
		result = append(result, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate budgets: %w", err)
	}
	return result, nil
}

// AddTransaction атомарно проверяет лимит бюджета и вставляет транзакцию.
//
// Если по категории задан бюджет и spent + amount > limit, возвращается
// доменная ошибка ErrBudgetExceeded. Проверка и вставка выполняются в одной
// транзакции с блокировкой строки бюджета (SELECT ... FOR UPDATE).
func (r *Repository) AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	dbtx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = dbtx.Rollback() }()

	var limit float64
	err = dbtx.QueryRowContext(ctx,
		`SELECT limit_amount FROM budgets WHERE category = $1 FOR UPDATE`, tx.Category).Scan(&limit)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// Бюджет не задан — добавление разрешено.
	case err != nil:
		return domain.Transaction{}, fmt.Errorf("failed to check budget: %w", err)
	default:
		var spent float64
		const spentQuery = `SELECT COALESCE(SUM(amount), 0) FROM expenses WHERE category = $1`
		if err := dbtx.QueryRowContext(ctx, spentQuery, tx.Category).Scan(&spent); err != nil {
			return domain.Transaction{}, fmt.Errorf("failed to calculate spent: %w", err)
		}
		if spent+tx.Amount > limit {
			return domain.Transaction{}, domain.NewBudgetExceeded(tx.Category, limit, spent, tx.Amount)
		}
	}

	date := domain.DateOnly(tx.Date)
	const insert = `INSERT INTO expenses(amount, category, description, date)
VALUES($1, $2, $3, $4)
RETURNING id`
	var id int64
	if err := dbtx.QueryRowContext(ctx, insert, tx.Amount, tx.Category, tx.Description, date).Scan(&id); err != nil {
		return domain.Transaction{}, fmt.Errorf("failed to add transaction: %w", err)
	}

	if err := dbtx.Commit(); err != nil {
		return domain.Transaction{}, fmt.Errorf("failed to commit transaction: %w", err)
	}

	tx.ID = id
	tx.Date = date
	return tx, nil
}

// ListTransactions возвращает все транзакции (по дате и ID по убыванию).
// Пустой результат — не-nil срез.
func (r *Repository) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	const query = `SELECT id, amount, category, COALESCE(description, ''), date
FROM expenses
ORDER BY date DESC, id DESC`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to list transactions: %w", err)
	}
	defer rows.Close()

	result := make([]domain.Transaction, 0)
	for rows.Next() {
		var tx domain.Transaction
		if err := rows.Scan(&tx.ID, &tx.Amount, &tx.Category, &tx.Description, &tx.Date); err != nil {
			return nil, fmt.Errorf("failed to scan transaction: %w", err)
		}
		result = append(result, tx)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate transactions: %w", err)
	}
	return result, nil
}

// SumByCategory возвращает суммарные расходы по категории.
func (r *Repository) SumByCategory(ctx context.Context, category string) (float64, error) {
	var spent float64
	const query = `SELECT COALESCE(SUM(amount), 0) FROM expenses WHERE category = $1`
	if err := r.db.QueryRowContext(ctx, query, category).Scan(&spent); err != nil {
		return 0, fmt.Errorf("failed to calculate spent for %q: %w", category, err)
	}
	return spent, nil
}

// CategoryTotals агрегирует расходы по категориям за интервал [from, to].
func (r *Repository) CategoryTotals(ctx context.Context, from, to time.Time) ([]domain.ReportCategory, error) {
	const query = `SELECT category, COALESCE(SUM(amount), 0)
FROM expenses
WHERE date >= $1 AND date <= $2
GROUP BY category
ORDER BY category`
	rows, err := r.db.QueryContext(ctx, query, from, to)
	if err != nil {
		return nil, fmt.Errorf("failed to build report summary: %w", err)
	}
	defer rows.Close()

	result := make([]domain.ReportCategory, 0)
	for rows.Next() {
		var item domain.ReportCategory
		if err := rows.Scan(&item.Category, &item.Total); err != nil {
			return nil, fmt.Errorf("failed to scan report row: %w", err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate report rows: %w", err)
	}
	return result, nil
}

// Reset полностью очищает таблицы (используется в интеграционных тестах).
func (r *Repository) Reset(ctx context.Context) error {
	if _, err := r.db.ExecContext(ctx, `TRUNCATE TABLE expenses, budgets RESTART IDENTITY`); err != nil {
		return fmt.Errorf("failed to reset database: %w", err)
	}
	return nil
}

// getenv возвращает значение переменной окружения или значение по умолчанию.
func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
