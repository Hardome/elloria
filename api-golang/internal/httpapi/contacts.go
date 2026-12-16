package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Hardome/elloria/api-golang/internal/contacts"
)

func (server *Handler) createContact(w http.ResponseWriter, req *http.Request) {
	input, ok := readContact(w, req)
	if !ok {
		return
	}
	row, err := server.repo.Create(req.Context(), input)
	if err != nil {
		server.internalError(w)
		return
	}
	writeJSON(w, 201, struct {
		ID        int32  `json:"id"`
		Name      string `json:"name"`
		Phone     string `json:"phone"`
		CreatedAt string `json:"createdAt"`
	}{row.ID, row.Name, row.Phone, isoDateTime(row.CreatedAt)})
}

func (server *Handler) exportContacts(w http.ResponseWriter, req *http.Request) {
	key, duplicate := exportQueryKey(req.URL.RawQuery)
	if duplicate {
		writeValidation(w, []errorDetail{{"querystring.key", "Invalid input: expected string, received array"}})
		return
	}
	digest := sha256.Sum256([]byte(key))
	if key == "" || subtle.ConstantTimeCompare(digest[:], server.exportDigest[:]) != 1 {
		writeError(w, 401, "Unauthorized", "unauthenticated", "Неверный ключ выгрузки")
		return
	}
	xlsx, err := contacts.ExportWorkbook(req.Context(), server.repo)
	if err != nil {
		server.internalError(w)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="contacts_export_`+time.Now().UTC().Format(time.DateOnly)+`.xlsx"`)
	writeBytes(w, 200, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", xlsx.Bytes())
}

func exportQueryKey(query string) (string, bool) {
	var key string
	found := false
	for query != "" {
		var field string
		field, query, _ = strings.Cut(query, "&")
		name, value, _ := strings.Cut(field, "=")
		decoded, err := url.QueryUnescape(name)
		if err != nil || decoded != "key" {
			continue
		}
		if found {
			return "", true
		}
		found = true
		key, err = url.QueryUnescape(value)
		if err != nil {
			key = strings.ReplaceAll(value, "+", " ")
		}
	}
	return key, false
}
