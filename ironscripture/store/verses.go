package store

import "context"

type CreateVerseParams struct {
	Date  string
	Title string
	Verse string
}

func (d DB) CreateVerse(ctx context.Context, params CreateVerseParams) error {
	_, err := d.db.ExecContext(ctx, "INSERT INTO verses (date, title, verse) VALUES (?, ?, ?)", params.Date, params.Title, params.Verse)
	if err != nil {
		return err
	}
	return nil
}

type verseAssignFn func(date, title, verse string)

func (d DB) ListVerses(ctx context.Context, assignFn verseAssignFn) error {
	rows, err := d.db.QueryContext(ctx, "SELECT date, title, verse FROM verses")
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
