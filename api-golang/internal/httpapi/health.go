package httpapi

import (
	"net/http"
	"time"
)

func isoDateTime(date time.Time) string {
	return date.UTC().Format("2006-01-02T15:04:05.000Z")
}

type healthStatus struct {
	Status string `json:"status"`
}

func (server *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, struct {
		healthStatus
		Timestamp   string `json:"timestamp"`
		Environment string `json:"environment"`
	}{
		healthStatus: healthStatus{"OK"},
		Timestamp:    isoDateTime(time.Now()),
		Environment:  server.cfg.Environment,
	})
}

func (server *Handler) live(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, healthStatus{"alive"})
}

func (server *Handler) ready(w http.ResponseWriter, req *http.Request) {
	if err := server.repo.Ready(req.Context()); err != nil {
		writeJSON(w, 503, healthStatus{"not_ready"})
		return
	}

	writeJSON(w, 200, healthStatus{"ready"})
}
