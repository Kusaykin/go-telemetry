package logger

import "strings"

// Truncate обрезает s до limit байт и добавляет многоточие, чтобы данные клиента не
// раздували лог. Строку не длиннее limit возвращает без изменений.
func Truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}

	return strings.ToValidUTF8(s[:limit], "") + "…"
}
