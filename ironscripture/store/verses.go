package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
)

type CreateVerseParams struct {
	Date       string
	Title      string
	Verse      string
	SourceData string
}

var ErrNoRows = errors.New("no rows in result set")

// CreateVerse saves a verse unless its date already has one. It reports whether
// the verse was saved.
func (d DB) CreateVerse(ctx context.Context, params CreateVerseParams) (bool, error) {
	res, err := d.db.ExecContext(ctx, "INSERT OR IGNORE INTO verses (date, title, verse, source_data) VALUES (?, ?, ?, ?)", params.Date, params.Title, params.Verse, params.SourceData)
	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (d DB) ListRecentTitles(ctx context.Context, limit int) ([]string, error) {
	rows, err := d.db.QueryContext(ctx, "SELECT title FROM verses ORDER BY date DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	titles := make([]string, 0, limit)
	var t string
	for rows.Next() {
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		titles = append(titles, t)
	}

	return titles, nil
}

type ListOrdering string

const (
	Desc ListOrdering = "DESC"
	Asc  ListOrdering = "ASC"
)

func (d DB) ListVerses(ctx context.Context, assignFn func(date, title, verse string), order ListOrdering) error {
	base := "SELECT date, title, verse FROM verses ORDER BY date %s"
	if !slices.Contains([]ListOrdering{Desc, Asc}, order) {
		return errors.New("invalid order")
	}

	q := fmt.Sprintf(base, order)
	rows, err := d.db.QueryContext(ctx, q)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			date  string
			title string
			verse string
		)
		if err := rows.Scan(&date, &title, &verse); err != nil {
			return err
		}

		assignFn(date, title, verse)
	}

	if err := rows.Err(); err != nil {
		return err
	}

	return nil
}

func (d DB) GetVerseCount(ctx context.Context) (int, error) {
	var count int
	err := d.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM verses").Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (d DB) GetVerse(ctx context.Context, dateString string, assignFn func(date, title, verse string)) error {
	var date, title, verse string
	err := d.db.QueryRowContext(ctx, "SELECT date, title, verse FROM verses WHERE date = ?", dateString).Scan(&date, &title, &verse)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %s", ErrNoRows, err)
	}

	if err != nil {
		return err
	}

	assignFn(date, title, verse)

	return nil
}

func (d DB) VerseExists(ctx context.Context, dateString string) (bool, error) {
	var exists bool
	err := d.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM verses WHERE date = ?)", dateString).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists, nil
}
