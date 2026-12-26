package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"

	"github.com/Hardome/elloria/api-golang/internal/contacts"
	"github.com/Hardome/elloria/api-golang/internal/postgres"
)

const migrationDir = "../../../api/src/db/migrations"

func temporaryDatabase(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()

	source := os.Getenv("TEST_DATABASE_URL")

	if source == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration tests")
	}

	admin, err := postgres.Open(t.Context(), source)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(admin.Close)

	var suffix [8]byte

	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}

	name := "elloria_go_test_" + hex.EncodeToString(suffix[:])
	identifier := pgx.Identifier{name}.Sanitize()

	if _, err := admin.Exec(t.Context(), "CREATE DATABASE "+identifier); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if _, err := admin.Exec(ctx, "DROP DATABASE "+identifier+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})

	address, err := url.Parse(source)
	if err != nil {
		t.Fatal("invalid TEST_DATABASE_URL")
	}

	address.Path, address.RawPath = "/"+name, ""
	pool, err := postgres.Open(t.Context(), address.String())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	return pool, address.String()
}

func TestPostgreSQLContacts(t *testing.T) {
	pool, _ := temporaryDatabase(t)
	handler := testAPIConfig(t, contacts.NewRepository(pool), nil, io.Discard)
	requireStatus(t, request(handler, "GET", "/health/ready", ""), 503)
	requireStatus(t, request(handler, "GET", "/health/live", ""), 200)

	// Два запуска с пустой схемой должны применить начальную миграцию один раз.
	var workers sync.WaitGroup
	errs := make(chan error, 2)

	for range 2 {
		workers.Go(func() { errs <- postgres.Migrate(t.Context(), pool, migrationDir) })
	}

	workers.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	requireStatus(t, request(handler, "GET", "/health/ready", ""), 200)
	verifyMigrationJournal(t, pool)

	resp := request(handler, "POST", "/contacts", `{"name":"  Иван  ","phone":"+7 (999) 123-45-67"}`, "Content-Type", "application/json")
	requireStatus(t, resp, 201)

	var contact struct {
		ID                     int32
		Name, Phone, CreatedAt string
	}

	if err := json.Unmarshal(resp.Body.Bytes(), &contact); err != nil {
		t.Fatal(err)
	}

	var dbName, dbPhone string
	var dbDate time.Time
	if err := pool.QueryRow(t.Context(), "SELECT name, phone, created_at FROM contacts WHERE id = $1", contact.ID).
		Scan(&dbName, &dbPhone, &dbDate); err != nil {
		t.Fatal(err)
	}

	if contact.Name != "Иван" || contact.Name != dbName || contact.Phone != dbPhone || contact.CreatedAt != isoDateTime(dbDate) {
		t.Fatalf("contact or database values incorrect: %+v", contact)
	}

	if err := postgres.Migrate(t.Context(), pool, migrationDir); err != nil {
		t.Fatal(err)
	}

	verifyMigrationJournal(t, pool)

	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM contacts").Scan(&count); err != nil || count != 1 {
		t.Fatalf("contacts after migration retry: %d (%v)", count, err)
	}

	if _, err := pool.Exec(t.Context(), `
		INSERT INTO contacts (name, phone, created_at)
		SELECT 'Заявка ' || seq, '+7 (999) 123-45-67', '2026-01-02T03:04:05Z'::timestamptz
		FROM generate_series(1, 500) seq`); err != nil {
		t.Fatal(err)
	}

	rows := exportedRows(t, handler, true)
	if len(rows) != 502 {
		t.Fatalf("row count = %d, want 502", len(rows))
	}

	for i, row := range rows[1:] {
		if len(row) != 4 || row[0] != strconv.Itoa(int(contact.ID)+i) || row[2] != contact.Phone {
			t.Fatalf("unexpected row %d: %v", i+2, row)
		}
	}

	if last := rows[len(rows)-1]; last[1] != "Заявка 500" || last[3] != "02.01.2026, 08:04:05" {
		t.Fatalf("unexpected last row: %v", last)
	}

	if _, err := pool.Exec(t.Context(), "DELETE FROM contacts"); err != nil {
		t.Fatal(err)
	}

	if rows := exportedRows(t, handler, false); len(rows) != 1 {
		t.Fatalf("empty export row count = %d, want 1", len(rows))
	}
}

func exportedRows(t *testing.T, handler *Handler, checkStyle bool) [][]string {
	t.Helper()

	resp := request(handler, "GET", "/contacts/export?key="+testKey, "")
	requireStatus(t, resp, 200)
	if resp.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" ||
		resp.Header().Get("Content-Disposition") != `attachment; filename="contacts_export_`+time.Now().UTC().Format(time.DateOnly)+`.xlsx"` {
		t.Fatalf("export headers = %v", resp.Header())
	}

	book, err := excelize.OpenReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	defer book.Close()

	if got := book.GetSheetList(); !reflect.DeepEqual(got, []string{"Contacts"}) {
		t.Fatalf("sheets = %v", got)
	}

	rows, err := book.GetRows("Contacts")
	if err != nil || len(rows) == 0 || !reflect.DeepEqual(rows[0], []string{"ID", "Имя", "Телефон", "Дата создания"}) {
		t.Fatalf("invalid workbook header: %v", err)
	}

	if checkStyle {
		styleID, err := book.GetCellStyle("Contacts", "A1")
		if err != nil {
			t.Fatal(err)
		}

		style, err := book.GetStyle(styleID)
		if err != nil || style.Font == nil || !style.Font.Bold || !reflect.DeepEqual(style.Fill.Color, []string{"E0E0E0"}) {
			t.Fatalf("invalid workbook header style: %+v (%v)", style, err)
		}

		for i, col := range []string{"A", "B", "C", "D"} {
			width, err := book.GetColWidth("Contacts", col)
			if err != nil || width != []float64{10, 30, 20, 24}[i] {
				t.Fatalf("column %s width = %v (%v)", col, width, err)
			}
		}
	}

	return rows
}

func verifyMigrationJournal(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(migrationDir, "meta", "_journal.json"))
	if err != nil {
		t.Fatal(err)
	}

	var journal struct {
		Entries []struct {
			When int64  `json:"when"`
			Tag  string `json:"tag"`
		} `json:"entries"`
	}

	if err := json.Unmarshal(data, &journal); err != nil {
		t.Fatal(err)
	}

	rows, err := pool.Query(t.Context(), "SELECT hash, created_at FROM drizzle.__drizzle_migrations ORDER BY created_at")
	if err != nil {
		t.Fatal(err)
	}

	defer rows.Close()

	for _, entry := range journal.Entries {
		sql, err := os.ReadFile(filepath.Join(migrationDir, entry.Tag+".sql"))
		if err != nil {
			t.Fatal(err)
		}

		var hash string
		var when int64
		if !rows.Next() || rows.Scan(&hash, &when) != nil ||
			hash != fmt.Sprintf("%x", sha256.Sum256(sql)) || when != entry.When {
			t.Fatal("migration journal does not match the shared SQL files")
		}
	}

	if rows.Next() || rows.Err() != nil {
		t.Fatalf("unexpected migration journal rows: %v", rows.Err())
	}
}

func TestDrizzleMigrationCompatibility(t *testing.T) {
	if os.Getenv("TEST_DRIZZLE") != "1" {
		t.Skip("TEST_DRIZZLE=1 enables checks with the installed Fastify package")
	}

	for _, order := range []string{"drizzle-first", "go-first"} {
		t.Run(order, func(t *testing.T) {
			pool, databaseURL := temporaryDatabase(t)
			applyGo := func() {
				t.Helper()

				if err := postgres.Migrate(t.Context(), pool, migrationDir); err != nil {
					t.Fatal(err)
				}
			}

			applyDrizzle := func() {
				t.Helper()

				cmd := exec.CommandContext(t.Context(), "node", "--conditions=development", "src/commands/migrate.ts")
				cmd.Dir = "../../../api"
				cmd.Env = append(cmd.Environ(), "DATABASE_URL="+databaseURL)

				if err := cmd.Run(); err != nil {
					t.Fatalf("Drizzle migration failed: %v", err)
				}
			}

			first, second := applyDrizzle, applyGo
			if order == "go-first" {
				first, second = second, first
			}

			first()
			verifyMigrationJournal(t, pool)
			repo := contacts.NewRepository(pool)
			row, err := repo.Create(t.Context(), contacts.Input{Name: "Миграция", Phone: "+7 (999) 123-45-67"})
			if err != nil {
				t.Fatal(err)
			}

			second()
			verifyMigrationJournal(t, pool)

			var name string
			if err := pool.QueryRow(t.Context(), "SELECT name FROM contacts WHERE id = $1", row.ID).Scan(&name); err != nil || name != row.Name {
				t.Fatalf("existing row changed: %q (%v)", name, err)
			}
		})
	}
}
