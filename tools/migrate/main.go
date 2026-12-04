// Command migrate применяет SQL-миграции Goose к PostgreSQL.
//
// Используется контейнером migrate в docker-compose, а также может запускаться
// локально: go run ./tools/migrate up
//
// Параметры берутся из переменных окружения:
//   - GOOSE_DBSTRING или DATABASE_URL — DSN PostgreSQL;
//   - GOOSE_MIGRATION_DIR — каталог с миграциями (по умолчанию services/ledger/migrations).
//
// Поддерживаемые команды: up (по умолчанию), down, status, version, redo, reset.
package main

import (
	"context"
	"database/sql"
	"log"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func main() {
	command := "up"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	dsn := os.Getenv("GOOSE_DBSTRING")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		log.Fatal("не задан GOOSE_DBSTRING или DATABASE_URL")
	}

	dir := os.Getenv("GOOSE_MIGRATION_DIR")
	if dir == "" {
		dir = "services/ledger/migrations"
	}

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer func() { _ = db.Close() }()

	if err := goose.SetDialect("postgres"); err != nil {
		log.Fatalf("failed to set goose dialect: %v", err)
	}

	ctx := context.Background()
	if err := goose.RunContext(ctx, command, db, dir); err != nil {
		log.Fatalf("migration %q failed: %v", command, err)
	}
	log.Printf("migration %q completed successfully", command)
}
