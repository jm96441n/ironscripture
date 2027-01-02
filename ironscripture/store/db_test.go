package store

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jm96441n/ironscripture/migrations"
	_ "modernc.org/sqlite"
)

func TestNewDB(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx := context.Background()

	t.Run("successful connection", func(t *testing.T) {
		// Use in-memory SQLite for testing
		db, err := NewDB(ctx, logger, ":memory:")
		if err != nil {
			t.Fatalf("Expected no error, got: %v", err)
		}
		defer db.Close()

		if db.db == nil {
			t.Fatal("Expected db to be set, got nil")
		}
		if db.logger == nil {
			t.Fatal("Expected logger to be set, got nil")
		}
	})

	t.Run("invalid dsn", func(t *testing.T) {
		// This should fail because it's an invalid DSN format
		_, err := NewDB(ctx, logger, "invalid://dsn")
		if err == nil {
			t.Fatal("Expected error for invalid DSN, got nil")
		}
	})
}

func TestNewDB_WriteWaitsForReader(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	// Each :memory: connection is its own database, so only a file can conflict.
	db, err := NewDB(ctx, logger, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Failed to create test DB: %v", err)
	}
	defer db.Close()

	if err := db.RunMigrations(ctx, logger, migrations.MigrationsFS); err != nil {
		t.Fatalf("Failed to run migrations: %v", err)
	}

	// Enough rows that the query is still running, and holding its lock, after the first one.
	_, err = db.db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 300)
		INSERT INTO verses (date, title, verse, source_data) SELECT 'date ' || i, 'title', 'verse', 'source' FROM n`)
	if err != nil {
		t.Fatalf("Failed to seed verses: %v", err)
	}

	rows, err := db.db.QueryContext(ctx, "SELECT date FROM verses")
	if err != nil {
		t.Fatalf("Failed to query verses: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatalf("Expected a row, got none: %v", rows.Err())
	}

	closed := make(chan error, 1)
	go func() {
		time.Sleep(300 * time.Millisecond)
		closed <- rows.Close()
	}()

	created, err := db.CreateVerse(ctx, CreateVerseParams{Date: "2025-04-26", Title: "title", Verse: "verse", SourceData: "source"})
	if closeErr := <-closed; closeErr != nil {
		t.Fatalf("Failed to close rows: %v", closeErr)
	}
	if err != nil {
		t.Fatalf("Expected the save to wait for the reader, got: %v", err)
	}
	if !created {
		t.Fatal("Expected the verse to be reported as created")
	}
}

func TestDBClose(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx := context.Background()

	t.Run("successful close", func(t *testing.T) {
		db, err := NewDB(ctx, logger, ":memory:")
		if err != nil {
			t.Fatalf("Failed to create test DB: %v", err)
		}

		err = db.Close()
		if err != nil {
			t.Fatalf("Expected no error on close, got: %v", err)
		}
	})

	t.Run("error on double close", func(t *testing.T) {
		sqlDB, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			t.Fatalf("Failed to open DB: %v", err)
		}

		db := DB{
			db:     sqlDB,
			logger: logger,
		}

		// First close should succeed
		err = db.Close()
		if err != nil {
			t.Fatalf("Expected no error on first close, got: %v", err)
		}

		// Second close should succeed
		err = db.Close()
		if err != nil {
			t.Fatalf("Expected no error on second close, got %v", err)
		}
	})
}
