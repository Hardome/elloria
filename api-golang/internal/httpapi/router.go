package httpapi

import (
	"context"
	"crypto/sha256"
	"log/slog"
	"net/http"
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
	mux          *http.ServeMux
}

func New(cfg config.Config, repo contactStore, logger *slog.Logger, contractPath string) (*Handler, error) {
	server := &Handler{
		repo:         repo,
		logger:       logger,
		cfg:          cfg,
		exportDigest: sha256.Sum256([]byte(cfg.ExportKey)),
		limiter:      newRateLimiter(cfg.RateMax, cfg.RateWindow),
		mux:          http.NewServeMux(),
	}

	server.mux.HandleFunc("GET /health", server.health)
	server.mux.HandleFunc("GET /health/live", server.live)
	server.mux.HandleFunc("GET /health/ready", server.ready)
	server.mux.HandleFunc("POST /contacts", server.limited(server.createContact))
	server.mux.HandleFunc("GET /contacts/export", server.limited(server.exportContacts))
	server.mux.HandleFunc("/", notFound)

	if cfg.Environment == "development" || cfg.Environment == "test" {
		if err := server.registerDocumentation(contractPath); err != nil {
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
	server.mux.ServeHTTP(w, req)
}

func (server *Handler) limited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		ip := clientIP(req, server.cfg.Proxies)

		if !server.limiter.allow(w.Header(), ip, time.Now()) {
			writeError(w, 429, "Request Error", "rate_limited", "Превышен лимит запросов")
			return
		}

		next(w, req)
	}
}
