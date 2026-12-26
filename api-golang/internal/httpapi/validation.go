package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Hardome/elloria/api-golang/internal/contacts"
)

const bodyLimit = 2 * 1024 * 1024

var phoneRegexp = regexp.MustCompile(`^\+7 \(\d{3}\) \d{3}-\d{2}-\d{2}$`)

func readContact(w http.ResponseWriter, req *http.Request) (contacts.Input, bool) {
	mediaType, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, 415, "Request Error", "unsupported_media_type", "Ожидается application/json")
		return contacts.Input{}, false
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, bodyLimit))

	var sizeErr *http.MaxBytesError
	if errors.As(err, &sizeErr) {
		writeError(w, 413, "Request Error", "payload_too_large", "Превышен размер запроса")
		return contacts.Input{}, false
	}

	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(body, &fields) != nil || fields == nil {
		writeError(w, 400, "Request Error", "invalid_request", "Ожидается объект JSON")
		return contacts.Input{}, false
	}

	input, issues := validateContact(fields)
	if len(issues) > 0 {
		writeValidation(w, issues)
		return contacts.Input{}, false
	}

	return input, true
}

func validateContact(fields map[string]json.RawMessage) (contacts.Input, []errorDetail) {
	var input contacts.Input
	var issues []errorDetail

	var name string
	if json.Unmarshal(fields["name"], &name) != nil || strings.TrimSpace(name) == "" {
		issues = append(issues, errorDetail{"body.name", "Укажите имя"})
	} else if utf8.RuneCountInString(name) > 255 {
		issues = append(issues, errorDetail{"body.name", "Имя должно содержать до 255 символов"})
	}

	if json.Unmarshal(fields["phone"], &input.Phone) != nil || !phoneRegexp.MatchString(input.Phone) {
		issues = append(issues, errorDetail{"body.phone", "Укажите телефон в формате +7 (999) 123-45-67"})
	}

	for key := range fields {
		if key != "name" && key != "phone" {
			issues = append(issues, errorDetail{"body", "Допустимы только поля name и phone"})
			break
		}
	}

	input.Name = strings.TrimSpace(name)
	return input, issues
}
