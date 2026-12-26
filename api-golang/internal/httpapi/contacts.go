package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"net/url"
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
	}{
		ID:        row.ID,
		Name:      row.Name,
		Phone:     row.Phone,
		CreatedAt: isoDateTime(row.CreatedAt),
	})
}

func (server *Handler) exportContacts(w http.ResponseWriter, req *http.Request) {
	query, err := url.ParseQuery(req.URL.RawQuery)

	if err != nil || len(query["key"]) > 1 {
		writeValidation(w, []errorDetail{{"querystring.key", "Укажите один ключ выгрузки"}})
		return
	}

	key := query.Get("key")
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
