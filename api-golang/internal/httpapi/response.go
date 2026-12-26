package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
)

type errorDetail struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

type apiError struct {
	Error   string        `json:"error"`
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Details []errorDetail `json:"details,omitempty"`
}

func writeError(w http.ResponseWriter, status int, label, code, message string) {
	writeJSON(w, status, apiError{Error: label, Code: code, Message: message})
}

func writeValidation(w http.ResponseWriter, details []errorDetail) {
	writeJSON(w, 400, apiError{
		Error:   "Bad Request",
		Code:    "invalid_request",
		Message: "Ошибка проверки данных запроса",
		Details: details,
	})
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, 404, "Not Found", "not_found", "Маршрут не найден")
}

func (server *Handler) internalError(w http.ResponseWriter) {
	server.logger.Error("Ошибка обработки запроса", "status", 500)
	writeError(w, 500, "Internal Server Error", "internal_error", "Внутренняя ошибка сервера")
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		panic("не удалось сформировать JSON")
	}

	writeBytes(w, status, "application/json; charset=utf-8", body)
}

func writeBytes(w http.ResponseWriter, status int, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
