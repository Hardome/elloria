package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type migration struct {
	when       int64
	hash       string
	statements []string
}

func readMigrations(dir string) ([]migration, error) {
	source, err := os.ReadFile(filepath.Join(dir, "meta", "_journal.json"))

	if err != nil {
		return nil, errors.New("не удалось прочитать журнал миграций")
	}

	var journal struct {
		Entries []struct {
			When int64  `json:"when"`
			Tag  string `json:"tag"`
		} `json:"entries"`
	}

	if err := json.Unmarshal(source, &journal); err != nil || len(journal.Entries) == 0 {
		return nil, errors.New("некорректный журнал миграций")
	}

	var migrations []migration
	var last int64

	for _, entry := range journal.Entries {
		if entry.When <= last || entry.Tag == "" || filepath.Base(entry.Tag) != entry.Tag {
			return nil, errors.New("некорректная запись журнала миграций")
		}

		sql, err := os.ReadFile(filepath.Join(dir, entry.Tag+".sql"))
		if err != nil {
			return nil, errors.New("не удалось прочитать SQL миграции")
		}

		migrations = append(migrations, migration{
			when:       entry.When,
			hash:       fmt.Sprintf("%x", sha256.Sum256(sql)),
			statements: strings.Split(string(sql), "--> statement-breakpoint"),
		})

		last = entry.When
	}

	return migrations, nil
}

func Migrate(ctx context.Context, pool *pgxpool.Pool, dir string) error {
	migrations, err := readMigrations(dir)

	if err != nil {
		return err
	}

	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return applyMigrations(ctx, tx, migrations)
	})

	if err != nil {
		return errors.New("не удалось применить миграции PostgreSQL")
	}

	return nil
}

func applyMigrations(ctx context.Context, tx pgx.Tx, migrations []migration) error {
	// Drizzle читает тот же журнал. Эта блокировка сериализует запуски Go.
	for _, sql := range []string{
		"SELECT pg_advisory_xact_lock(1162628175, 1)",
		"CREATE SCHEMA IF NOT EXISTS drizzle",
		`CREATE TABLE IF NOT EXISTS drizzle.__drizzle_migrations (
			id serial PRIMARY KEY, hash text NOT NULL, created_at bigint
		)`,
	} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}

	var last int64
	err := tx.QueryRow(ctx, "SELECT coalesce(max(created_at), 0) FROM drizzle.__drizzle_migrations").Scan(&last)
	if err != nil {
		return err
	}

	for _, migration := range migrations {
		if migration.when <= last {
			continue
		}

		for _, statement := range migration.statements {
			if _, err := tx.Exec(ctx, statement); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO drizzle.__drizzle_migrations (hash, created_at)
			VALUES ($1, $2)`,
			migration.hash, migration.when); err != nil {
			return err
		}
	}

	return nil
}
