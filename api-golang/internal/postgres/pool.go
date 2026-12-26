package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Open(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, errors.New("некорректные параметры подключения PostgreSQL")
	}

	config.ConnConfig.ConnectTimeout = 3 * time.Second
	config.ConnConfig.RuntimeParams["statement_timeout"] = "10000"
	config.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(ctx, config)

	if err != nil {
		return nil, errors.New("не удалось создать пул PostgreSQL")
	}

	return pool, nil
}
