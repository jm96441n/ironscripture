package store

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/jm96441n/ironscripture/migrations"
	_ "modernc.org/sqlite"
)

func setupTestDB(t *testing.T) (DB, context.Context) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx := context.Background()

	db, err := NewDB(ctx, logger, ":memory:")
	if err != nil {
		t.Fatalf("Failed to create test DB: %v", err)
	}

	err = db.RunMigrations(ctx, logger, migrations.MigrationsFS)
	if err != nil {
		t.Fatalf("Failed to create test table: %v", err)
	}

	return db, ctx
}

func TestCreateVerse(t *testing.T) {
	db, ctx := setupTestDB(t)
	defer db.Close()

	t.Run("successful creation", func(t *testing.T) {
		params := CreateVerseParams{
			Date:       "2025-04-26",
			Title:      "Wheymen 5:5",
			Verse:      "He who counts not his macros lives a life of despair, but he who measures his scoops shall achieve swoliness.",
			SourceData: "# Wheymen 5:5 \n\nHe who counts not his macros lives a life of despair, but he who measures his scoops shall achieve swoliness.\n",
		}

		err := db.CreateVerse(ctx, params)
		if err != nil {
			t.Fatalf("Expected no error, got: %v", err)
		}

		// Verify the verse was created
		var count int
		err = db.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM verses").Scan(&count)
		if err != nil {
			t.Fatalf("Failed to query verse count: %v", err)
		}

		if count != 1 {
			t.Fatalf("Expected 1 verse, got %d", count)
		}

		// Verify the content
		var date, title, verse string
		err = db.db.QueryRowContext(ctx, "SELECT date, title, verse FROM verses").Scan(&date, &title, &verse)
		if err != nil {
			t.Fatalf("Failed to query verse: %v", err)
		}

		if date != params.Date || title != params.Title || verse != params.Verse {
			t.Fatalf("Verse data mismatch. Got date=%s, title=%s", date, title)
		}
	})

	t.Run("duplicate creation", func(t *testing.T) {
		// SQLite doesn't enforce uniqueness by default, so we need to create a unique constraint
		_, err := db.db.ExecContext(ctx, "CREATE UNIQUE INDEX IF NOT EXISTS idx_verses_date_title ON verses(date, title)")
		if err != nil {
			t.Fatalf("Failed to create unique index: %v", err)
		}

		// Insert first verse
		params := CreateVerseParams{
			Date:       "2025-04-27",
			Title:      "Quadricles 8:12",
			Verse:      "Thou shalt squat deep, and thy quads shall grow mighty, and the temple of thy body shall be swole.",
			SourceData: "# Quadricles 8:12\n\nThou shalt squat deep, and thy quads shall grow mighty, and the temple of thy body shall be swole.\n",
		}
		err = db.CreateVerse(ctx, params)
		if err != nil {
			t.Fatalf("Expected no error on first insert, got: %v", err)
		}

		// Try to insert the same verse again
		err = db.CreateVerse(ctx, params)
		if err == nil {
			t.Fatal("Expected error on duplicate insert, got nil")
		}
	})
}

func TestListVerses(t *testing.T) {
	db, ctx := setupTestDB(t)
	defer db.Close()

	// Insert test verses
	testVerses := []CreateVerseParams{
		{Date: "2025-04-26", Title: "Flexodus 3:16", Verse: "And Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'", SourceData: "# Flexodus 3:16 \n\nAnd Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'"},
		{Date: "2025-04-27", Title: "Gainesis 2:5", Verse: "On the fifth day, the Almighty created protein powder, and He saw that the gains were good.", SourceData: "# Gainesis 2:5 \n\nOn the fifth day, the Almighty created protein powder, and He saw that the gains were good."},
		{Date: "2025-04-28", Title: "Bicepticus 7:12", Verse: "Blessed are the spotters, for they shall inherit the power rack and never drop their bros.", SourceData: "# Bicepticus 7:12 \n\nBlessed are the spotters, for they shall inherit the power rack and never drop their bros."},
	}

	for _, v := range testVerses {
		err := db.CreateVerse(ctx, v)
		if err != nil {
			t.Fatalf("Failed to insert test verse: %v", err)
		}
	}

	t.Run("list all verses", func(t *testing.T) {
		var verses []CreateVerseParams
		err := db.ListVerses(ctx, func(date, title, verse string) {
			verses = append(verses, CreateVerseParams{
				Date:       date,
				Title:      title,
				Verse:      verse,
				SourceData: "# " + title + " \n\n" + verse,
			})
		})
		if err != nil {
			t.Fatalf("Expected no error, got: %v", err)
		}

		if len(verses) != len(testVerses) {
			t.Fatalf("Expected %d verses, got %d", len(testVerses), len(verses))
		}

		// Verify each verse was returned correctly
		// Map the verses for easier lookup
		verseMap := make(map[string]CreateVerseParams)
		for _, v := range verses {
			key := v.Date + "-" + v.Title
			verseMap[key] = v
		}

		for _, expected := range testVerses {
			key := expected.Date + "-" + expected.Title
			actual, found := verseMap[key]
			if !found {
				t.Fatalf("Expected verse not found: %s", key)
			}

			if actual.Date != expected.Date || actual.Title != expected.Title || actual.Verse != expected.Verse {
				t.Fatalf("Verse mismatch for %s. Expected: %+v, Got: %+v", key, expected, actual)
			}
		}
	})

	t.Run("empty table", func(t *testing.T) {
		// Create a new DB to start fresh
		emptyDB, emptyCtx := setupTestDB(t)
		defer emptyDB.Close()

		var verses []CreateVerseParams
		err := emptyDB.ListVerses(emptyCtx, func(date, title, verse string) {
			verses = append(verses, CreateVerseParams{
				Date:       date,
				Title:      title,
				Verse:      verse,
				SourceData: "# " + title + " \n\n" + verse,
			})
		})
		if err != nil {
			t.Fatalf("Expected no error, got: %v", err)
		}

		if len(verses) != 0 {
			t.Fatalf("Expected 0 verses, got %d", len(verses))
		}
	})
}
