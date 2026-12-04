package domain

import "strings"

// Budget представляет лимит расходов по определённой категории.
type Budget struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Period   string  `json:"period,omitempty"`
}

// Validate проверяет корректность полей бюджета:
//   - Category не пустая (с учётом пробелов);
//   - Limit > 0.
func (b Budget) Validate() error {
	if strings.TrimSpace(b.Category) == "" {
		return ErrEmptyCategory
	}
	if b.Limit <= 0 {
		return ErrInvalidLimit
	}
	return nil
}
