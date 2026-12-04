package domain

import (
	"strings"
	"time"
)

// Validatable — интерфейс для объектов, поддерживающих валидацию своих данных.
type Validatable interface {
	Validate() error
}

// CheckValid валидирует любой объект типа Validatable (полиморфизм).
func CheckValid(v Validatable) error {
	return v.Validate()
}

// NormalizeCategory приводит категорию к каноническому виду:
// обрезает пробелы и переводит в нижний регистр.
func NormalizeCategory(category string) string {
	return strings.ToLower(strings.TrimSpace(category))
}

// DateOnly отбрасывает время и приводит дату к полуночи UTC.
func DateOnly(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// ParseDate разбирает дату из строки. Поддерживаются форматы YYYY-MM-DD и RFC3339.
// Пустая строка возвращает нулевое время без ошибки (дата будет проставлена
// бизнес-логикой как текущая). Некорректное значение или год вне диапазона
// [1970, 2100] возвращает ErrInvalidDate.
func ParseDate(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}

	for _, layout := range []string{time.RFC3339, time.DateOnly} {
		parsed, err := time.Parse(layout, value)
		if err != nil {
			continue
		}
		if parsed.Year() < 1970 || parsed.Year() > 2100 {
			return time.Time{}, ErrInvalidDate
		}
		return parsed, nil
	}
	return time.Time{}, ErrInvalidDate
}
