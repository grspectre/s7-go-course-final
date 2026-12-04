// Package domain содержит доменные модели сервиса учёта личных финансов,
// их валидацию и доменные ошибки. Пакет не зависит от инфраструктуры
// (SQL, Redis, gRPC) и является ядром Clean Architecture.
package domain

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidAmount возвращается, если сумма транзакции меньше или равна нулю.
	ErrInvalidAmount = errors.New("сумма транзакции должна быть строго больше нуля")
	// ErrEmptyCategory возвращается, если категория не указана или состоит только из пробелов.
	ErrEmptyCategory = errors.New("категория не может быть пустой")
	// ErrInvalidLimit возвращается, если лимит бюджета меньше или равен нулю.
	ErrInvalidLimit = errors.New("лимит бюджета должен быть строго больше нуля")
	// ErrInvalidDate возвращается, если дата транзакции некорректна.
	ErrInvalidDate = errors.New("некорректная дата транзакции")
	// ErrBudgetExceeded — базовое значение ошибки превышения лимита бюджета.
	ErrBudgetExceeded = errors.New("budget exceeded")
	// ErrInvalidDateRange возвращается при некорректном интервале отчёта.
	ErrInvalidDateRange = errors.New("некорректный интервал отчёта: начало позже конца")
)

// BudgetExceededError предоставляет детальную информацию о превышении бюджета.
// Ошибка совместима с ErrBudgetExceeded через errors.Is.
type BudgetExceededError struct {
	Category string
	Limit    float64
	Current  float64
	Amount   float64
}

func (e *BudgetExceededError) Error() string {
	return fmt.Sprintf("лимит по категории %q превышен: лимит %.2f, текущие траты %.2f, сумма транзакции %.2f (итого %.2f)",
		e.Category, e.Limit, e.Current, e.Amount, e.Current+e.Amount)
}

// Unwrap позволяет errors.Is(err, ErrBudgetExceeded) находить базовую ошибку.
func (e *BudgetExceededError) Unwrap() error {
	return ErrBudgetExceeded
}

// NewBudgetExceeded формирует обёрнутую ошибку превышения бюджета.
func NewBudgetExceeded(category string, limit, current, amount float64) error {
	return fmt.Errorf("%w: %w", ErrBudgetExceeded, &BudgetExceededError{
		Category: category,
		Limit:    limit,
		Current:  current,
		Amount:   amount,
	})
}
