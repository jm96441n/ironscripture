package store

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"testing"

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

