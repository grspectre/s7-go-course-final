package http

import (
	"bytes"
	"encoding/json"
	"net/http"
)

// writeJSON сериализует v в JSON и отправляет ответ с указанным статусом.
//
// HTML-экранирование отключено: иначе кириллица в сообщениях об ошибках
// превращается в \uXXXX-последовательности, и единый формат ошибки читается
// глазами куда хуже. Ответ отдаётся как application/json (см. ContentTypeJSON).
func writeJSON(w http.ResponseWriter, status int, v any) {
	buf := new(bytes.Buffer)
	encoder := json.NewEncoder(buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		http.Error(w, `{"error":"internal server error"}`, http.StatusInternalServerError)
		return
	}

	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// writeError отправляет ошибку единого формата: {"error": "текст ошибки"}.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

// writeRaw отправляет сырой ответ (например CSV) с указанным Content-Type.
func writeRaw(w http.ResponseWriter, status int, contentType string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
