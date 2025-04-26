package store

import (
	"context"
	"database/sql"
	"log/slog"
)

type DB struct {
	db     *sql.DB
	logger *slog.Logger
}

func NewDB(ctx context.Context, logger *slog.Logger, dsn string) (DB, error) {
	logger.Info("setting up db")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		logger.ErrorContext(ctx, "Error opening database", slog.Any("err", err))
		return DB{}, err
	}

	logger.Info("opened db, starting ping")

	err = db.PingContext(ctx)
	if err != nil {
		logger.ErrorContext(ctx, "Error pinging database", slog.Any("err", err))
		return DB{}, err
	}

	return DB{
		db:     db,
		logger: logger,
	}, nil
}

func (d DB) Close() error {
	d.logger.Info("closing db")
	if err := d.db.Close(); err != nil {
		d.logger.Error("Error closing database", slog.Any("err", err))
		return err
	}
	d.logger.Info("closed db")
	return nil
}
