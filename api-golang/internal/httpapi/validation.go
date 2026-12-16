package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"github.com/Hardome/elloria/api-golang/internal/contacts"
	"github.com/Hardome/elloria/api-golang/internal/jsstring"
)

const bodyLimit = 2 * 1024 * 1024

const phonePattern = `^\+7 \(\d{3}\) \d{3}-\d{2}-\d{2}$`

var phoneRegexp = regexp.MustCompile(phonePattern)

func readContact(w http.ResponseWriter, req *http.Request) (contacts.Input, bool) {
	rawType := req.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(rawType)
	if mediaType != "application/json" && mediaType != "text/plain" && (rawType != "" || req.ContentLength != 0) {
		writeError(w, 415, "Request Error", "unsupported_media_type", "Unsupported Media Type")
		return contacts.Input{}, false
	}
	if req.ContentLength > bodyLimit {
		writeError(w, 413, "Request Error", "payload_too_large", "Request body is too large")
		return contacts.Input{}, false
	}
	body, err := io.ReadAll(req.Body)
	var sizeErr *http.MaxBytesError
	if errors.As(err, &sizeErr) {
		writeError(w, 413, "Request Error", "payload_too_large", "Request body is too large")
		return contacts.Input{}, false
	}
	if err != nil {
		writeError(w, 400, "Request Error", "invalid_request", "Request body size did not match Content-Length")
		return contacts.Input{}, false
	}
	if mediaType == "application/json" && len(body) == 0 {
		writeError(w, 400, "Request Error", "invalid_request", "Body cannot be empty when content-type is set to 'application/json'")
		return contacts.Input{}, false
	}
	if mediaType == "text/plain" {
		writeValidation(w, []errorDetail{{"body.", "Invalid input: expected object, received string"}})
		return contacts.Input{}, false
	}
	var value any = map[string]any{}
	if len(body) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if !json.Valid(body) || decoder.Decode(&value) != nil || hasPrototypeKey(value) {
			writeError(w, 400, "Request Error", "invalid_request", "Body is not valid JSON but content-type is set to 'application/json'")
			return contacts.Input{}, false
		}
	}
	input, issues := validateContact(value, body)
	if len(issues) != 0 {
		writeValidation(w, issues)
		return contacts.Input{}, false
	}
	return input, true
}

func validateContact(value any, body []byte) (contacts.Input, []errorDetail) {
	fields, ok := value.(map[string]any)
	if !ok {
		return contacts.Input{}, []errorDetail{{"body.", "Invalid input: expected object, received " + jsonType(value)}}
	}
	var issues []errorDetail
	name := jsstring.TrimSpace(validateString(fields, "name", &issues))
	phone := validateString(fields, "phone", &issues)
	if !onlyContactFields(fields) {
		keys := unknownContactKeys(body)
		message := "Unrecognized keys: "
		if len(keys) == 1 {
			message = "Unrecognized key: "
		}
		issues = append(issues, errorDetail{"body.", message + strings.Join(keys, ", ")})
	}
	return contacts.Input{Name: name, Phone: phone}, issues
}

func onlyContactFields(fields map[string]any) bool {
	for key := range fields {
		if key != "name" && key != "phone" {
			return false
		}
	}
	return true
}

// Сохраняет порядок неизвестных полей из запроса для деталей ответа.
func unknownContactKeys(body []byte) []string {
	decoder := json.NewDecoder(bytes.NewReader(body))
	_, _ = decoder.Token()
	var keys []string
	seen := make(map[string]bool)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			break
		}
		key := token.(string)
		if key != "name" && key != "phone" && !seen[key] {
			keys = append(keys, `"`+key+`"`)
			seen[key] = true
		}
	}
	return keys
}

func validateString(fields map[string]any, key string, issues *[]errorDetail) string {
	path := "body." + key
	field, present := fields[key]
	value, ok := field.(string)
	if !ok {
		kind := "undefined"
		if present {
			kind = jsonType(field)
		}
		*issues = append(*issues, errorDetail{path, "Invalid input: expected string, received " + kind})
		return ""
	}
	if key == "name" && value == "" {
		*issues = append(*issues, errorDetail{path, "Too small: expected string to have >=1 characters"})
	}
	if jsstring.UTF16Len(value) > 255 {
		*issues = append(*issues, errorDetail{path, "Too big: expected string to have <=255 characters"})
	}
	switch {
	case key == "name" && jsstring.TrimSpace(value) == "":
		*issues = append(*issues, errorDetail{path, `Invalid string: must match pattern /\S/`})
	case key == "phone" && !phoneRegexp.MatchString(value):
		*issues = append(*issues, errorDetail{path, "Invalid string: must match pattern /" + phonePattern + "/"})
	}
	return value
}

func jsonType(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case json.Number:
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "string"
	}
}

func hasPrototypeKey(value any) bool {
	switch value := value.(type) {
	case map[string]any:
		if _, exists := value["__proto__"]; exists {
			return true
		}
		if constructor, ok := value["constructor"].(map[string]any); ok {
			if _, exists := constructor["prototype"]; exists {
				return true
			}
		}
		for _, child := range value {
			if hasPrototypeKey(child) {
				return true
			}
		}
	case []any:
		for _, child := range value {
			if hasPrototypeKey(child) {
				return true
			}
		}
	}
	return false
}
