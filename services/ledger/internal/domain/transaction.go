package domain

import (
	"strings"
	"time"
)

// Transaction представляет финансовую транзакцию.
type Transaction struct {
	ID          int64     `json:"id"`
	Amount      float64   `json:"amount"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	Date        time.Time `json:"date"`
}

// Validate проверяет корректность полей транзакции:
//   - Amount > 0;
//   - Category не пустая (с учётом пробелов);
//   - Date: если задана, год должен быть в диапазоне [1970, 2100].
func (tx Transaction) Validate() error {
	if tx.Amount <= 0 {
		return ErrInvalidAmount
	}
	if strings.TrimSpace(tx.Category) == "" {
		return ErrEmptyCategory
	}
	if !tx.Date.IsZero() && (tx.Date.Year() < 1970 || tx.Date.Year() > 2100) {
		return ErrInvalidDate
	}
	return nil
}
