package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/pressly/goose/v3"
)

// RunMigrations applies all pending migrations. It uses its own goose provider
// because goose's package-level functions share global state, which isn't safe
// when several databases are migrated at once.
func (d DB) RunMigrations(ctx context.Context, logger *slog.Logger, migrationsFS embed.FS) error {
	logger.InfoContext(ctx, "running migrations")

	migrations, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("opening migrations directory: %w", err)
	}

	provider, err := goose.NewProvider(goose.DialectSQLite3, d.db, migrations)
	if err != nil {
		return fmt.Errorf("creating goose provider: %w", err)
	}

	// Don't close the provider: that would close d.db.
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("applying migrations: %w", err)
	}

	for _, result := range results {
		logger.DebugContext(ctx, "applied migration", slog.String("result", result.String()))
	}

	logger.InfoContext(ctx, "finished running migrations", slog.Int("applied", len(results)))

	return nil
}
