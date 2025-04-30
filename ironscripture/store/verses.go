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

func (d DB) ListVerses(ctx context.Context, assignFn func(date, title, verse string)) error {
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

func (d DB) GetVerse(ctx context.Context, dateString string, assignFn func(date, title, verse string)) error {
	var date, title, verse string
	err := d.db.QueryRowContext(ctx, "SELECT date, title, verse FROM verses WHERE date = ?", dateString).Scan(&date, &title, &verse)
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
