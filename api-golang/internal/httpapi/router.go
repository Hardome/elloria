package httpapi

import (
	"context"
	"crypto/sha256"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Hardome/elloria/api-golang/internal/config"
	"github.com/Hardome/elloria/api-golang/internal/contacts"
)

type contactStore interface {
	contacts.ExportSource
	Create(context.Context, contacts.Input) (contacts.Row, error)
	Ready(context.Context) error
}

type Handler struct {
	repo         contactStore
	logger       *slog.Logger
	cfg          config.Config
	exportDigest [sha256.Size]byte
	limiter      *rateLimiter
	docs         *documentation
}

func New(cfg config.Config, repo contactStore, logger *slog.Logger, contractPath string) (*Handler, error) {
	server := &Handler{
		repo: repo, logger: logger, cfg: cfg, exportDigest: sha256.Sum256([]byte(cfg.ExportKey)),
		limiter: newRateLimiter(cfg.RateMax, cfg.RateWindow),
	}
	if cfg.Environment != "production" {
		var err error
		server.docs, err = loadDocumentation(contractPath)
		if err != nil {
			return nil, err
		}
	}
	return server, nil
}

type responseWriter struct {
	http.ResponseWriter
	status int
	head   bool
}

func (w *responseWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *responseWriter) Write(body []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if w.head {
		return len(body), nil
	}
	return w.ResponseWriter.Write(body)
}

func (server *Handler) ServeHTTP(writer http.ResponseWriter, req *http.Request) {
	w := &responseWriter{ResponseWriter: writer, head: req.Method == http.MethodHead}
	start := time.Now()
	defer func() {
		if recover() != nil {
			if w.status == 0 {
				server.internalError(w)
			} else {
				server.logger.Error("Ошибка после отправки заголовков")
			}
		}
		server.logger.Info("HTTP-запрос", "method", req.Method, "path", req.URL.EscapedPath(),
			"status", w.status, "duration_ms", time.Since(start).Milliseconds())
	}()

	if server.applyCORS(w, req) {
		return
	}
	setSecurityHeaders(w.Header(), server.cfg.Environment == "production")
	handler, limited := server.lookup(req)
	if limited && !server.limiter.allow(w.Header(), clientIP(req, server.cfg.Proxies), start) {
		writeError(w, 429, "Request Error", "rate_limited", "Превышен лимит запросов")
		return
	}
	req.Body = http.MaxBytesReader(writer, req.Body, bodyLimit)
	handler(w, req)
}

func (server *Handler) lookup(req *http.Request) (http.HandlerFunc, bool) {
	// Экранированный слеш остаётся частью сегмента, как в маршрутах Fastify.
	path := req.URL.Path
	if strings.Contains(strings.ToLower(req.URL.EscapedPath()), "%2f") {
		path = req.URL.EscapedPath()
	}
	if req.Method == http.MethodPost && path == "/contacts" {
		return server.createContact, true
	}
	if req.Method == http.MethodGet || req.Method == http.MethodHead {
		switch path {
		case "/contacts/export":
			return server.exportContacts, true
		case "/health":
			return server.health, false
		case "/health/live":
			return server.live, false
		case "/health/ready":
			return server.ready, false
		}
		if server.docs != nil {
			if handler := server.docs.lookup(path); handler != nil {
				return handler, true
			}
		}
	}
	return notFound, false
}
