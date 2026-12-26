package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Hardome/elloria/api-golang/internal/config"
	"github.com/Hardome/elloria/api-golang/internal/contacts"
	"github.com/Hardome/elloria/api-golang/internal/httpapi"
	"github.com/Hardome/elloria/api-golang/internal/postgres"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if err := config.LoadEnv(); err != nil {
		return err
	}

	switch {
	case len(args) == 0:
		cfg, err := config.Parse(os.LookupEnv)
		if err != nil {
			return err
		}

		return serve(ctx, cfg)
	case len(args) == 1 && args[0] == "migrate":
		databaseURL, err := config.ParseDatabaseURL(os.Getenv("DATABASE_URL"))
		if err != nil {
			return err
		}

		pool, err := postgres.Open(ctx, databaseURL)
		if err != nil {
			return err
		}

		defer pool.Close()

		return postgres.Migrate(ctx, pool, "../api/src/db/migrations")
	default:
		return errors.New("использование: elloria-api [migrate]")
	}
}

func serve(ctx context.Context, cfg config.Config) error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)

	if err != nil {
		return err
	}

	defer pool.Close()

	handler, err := httpapi.New(cfg, contacts.NewRepository(pool), logger, "../contracts/openapi.yaml")

	if err != nil {
		return err
	}

	server := &http.Server{
		Addr:              cfg.Address,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       72 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	done := make(chan error, 1)

	go func() { done <- server.ListenAndServe() }()

	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return errors.New("не удалось запустить HTTP-сервер")
		}

		return nil
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return errors.New("не удалось корректно остановить HTTP-сервер")
		}

		return nil
	}
}
