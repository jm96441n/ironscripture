package store

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/pressly/goose/v3"
)

func (d DB) RunMigrations(ctx context.Context, logger *slog.Logger, migrationsFS embed.FS) error {
	logger.Info("running migrations")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*2)
	defer cancel()

	goose.SetLogger(gooseLogger{ctx: ctx, logger: logger})

	goose.SetBaseFS(migrationsFS)

	if err := goose.SetDialect("sqlite"); err != nil {
		return err
	}

	err := goose.Up(d.db, "migrations")
	if err != nil {
		return err
	}

	logger.Info("ran goose up, closing db")

	return nil
}

type gooseLogger struct {
	ctx    context.Context
	logger *slog.Logger
}

func (n gooseLogger) Fatalf(format string, v ...interface{}) {
	n.logger.ErrorContext(n.ctx, fmt.Sprintf(format, v...))
	os.Exit(1)
}

func (n gooseLogger) Printf(format string, v ...interface{}) {
	n.logger.DebugContext(n.ctx, fmt.Sprintf(format, v...))
}
