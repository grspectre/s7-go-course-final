-- +goose Up
-- Таблица лимитов бюджетов по категориям.
CREATE TABLE IF NOT EXISTS budgets (
    id SERIAL PRIMARY KEY,
    category TEXT UNIQUE NOT NULL,
    limit_amount NUMERIC(14,2) NOT NULL CHECK (limit_amount > 0)
);

-- Таблица расходов (транзакций).
CREATE TABLE IF NOT EXISTS expenses (
    id SERIAL PRIMARY KEY,
    amount NUMERIC(14,2) NOT NULL CHECK (amount <> 0),
    category TEXT NOT NULL,
    description TEXT,
    date DATE NOT NULL
);

-- Индекс для быстрой агрегации расходов по категории и дате.
CREATE INDEX IF NOT EXISTS idx_expenses_category_date ON expenses (category, date);

-- +goose Down
DROP TABLE IF EXISTS expenses;
DROP TABLE IF EXISTS budgets;
