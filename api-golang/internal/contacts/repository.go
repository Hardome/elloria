package contacts

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const queryTimeout = 10 * time.Second

type Input struct {
	Name  string
	Phone string
}

type Row struct {
	ID        int32
	Name      string
	Phone     string
	CreatedAt time.Time
}

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) Repository {
	return Repository{pool: pool}
}

func (repo Repository) Create(ctx context.Context, input Input) (Row, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	var row Row
	err := repo.pool.QueryRow(ctx, `
		INSERT INTO contacts (name, phone) VALUES ($1, $2)
		RETURNING id, name, phone, created_at`, input.Name, input.Phone,
	).Scan(&row.ID, &row.Name, &row.Phone, &row.CreatedAt)

	return row, err
}

func (repo Repository) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	_, err := repo.pool.Exec(ctx, "SELECT id, name, phone, created_at, updated_at FROM contacts LIMIT 0")

	return err
}

func (repo Repository) ExportUpperBound(ctx context.Context) (int32, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	var id int32
	err := repo.pool.QueryRow(ctx, "SELECT coalesce(max(id), 0) FROM contacts").Scan(&id)

	return id, err
}

func (repo Repository) ExportBatch(ctx context.Context, afterID, upperBound int32) ([]Row, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	rows, err := repo.pool.Query(ctx, `
		SELECT id, name, phone, created_at FROM contacts
		WHERE id > $1 AND id <= $2 ORDER BY id LIMIT 500`, afterID, upperBound)

	if err != nil {
		return nil, err
	}

	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Row, error) {
		var contact Row
		err := row.Scan(&contact.ID, &contact.Name, &contact.Phone, &contact.CreatedAt)

		return contact, err
	})
}
