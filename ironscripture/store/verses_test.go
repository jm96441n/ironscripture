package store

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/jm96441n/ironscripture/migrations"
	"github.com/jm96441n/ironscripture/test"
	_ "modernc.org/sqlite"
)

func setupTestDB(t *testing.T, ctx context.Context) DB {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	db, err := NewDB(ctx, logger, ":memory:")
	if err != nil {
		t.Fatalf("Failed to create test DB: %v", err)
	}

	err = db.RunMigrations(ctx, logger, migrations.MigrationsFS)
	if err != nil {
		t.Fatalf("Failed to create test table: %v", err)
	}

	return db
}

func TestDB_CreateVerse_Success(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := setupTestDB(t, ctx)
	defer db.Close()

	params := CreateVerseParams{
		Date:       "2025-04-26",
		Title:      "Wheymen 5:5",
		Verse:      "He who counts not his macros lives a life of despair, but he who measures his scoops shall achieve swoliness.",
		SourceData: "# Wheymen 5:5 \n\nHe who counts not his macros lives a life of despair, but he who measures his scoops shall achieve swoliness.\n",
	}

	created, err := db.CreateVerse(ctx, params)
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if !created {
		t.Fatal("Expected the verse to be reported as created")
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
}

func TestDB_CreateVerse_DuplicateCreation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := setupTestDB(t, ctx)
	defer db.Close()

	var originalCount int
	err := db.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM verses").Scan(&originalCount)
	if err != nil {
		t.Fatalf("Failed to query verse count: %v", err)
	}
	// Insert first verse
	params := CreateVerseParams{
		Date:       "2025-04-27",
		Title:      "Quadricles 8:12",
		Verse:      "Thou shalt squat deep, and thy quads shall grow mighty, and the temple of thy body shall be swole.",
		SourceData: "# Quadricles 8:12\n\nThou shalt squat deep, and thy quads shall grow mighty, and the temple of thy body shall be swole.\n",
	}
	created, err := db.CreateVerse(ctx, params)
	if err != nil {
		t.Fatalf("Expected no error on first insert, got: %v", err)
	}
	if !created {
		t.Fatal("Expected the first insert to be reported as created")
	}

	var newCount int
	err = db.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM verses").Scan(&newCount)
	if err != nil {
		t.Fatalf("Failed to query verse count: %v", err)
	}

	if newCount != originalCount+1 {
		t.Fatalf("Expected verse count to increase by 1, got %d", newCount-originalCount)
	}

	// Try to insert the same verse again, should be no error as we use insert or ignore
	created, err = db.CreateVerse(ctx, params)
	if err != nil {
		t.Fatalf("Expected no error on duplicate insert, got: %v", err)
	}
	if created {
		t.Fatal("Expected the duplicate insert not to be reported as created")
	}

	var afterDupeInsertCount int
	err = db.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM verses").Scan(&afterDupeInsertCount)
	if err != nil {
		t.Fatalf("Failed to query verse count: %v", err)
	}

	if newCount != afterDupeInsertCount {
		t.Fatalf("Expected verse count to remain the same after duplicate insert, got %d", afterDupeInsertCount-newCount)
	}
}

func TestDB_ListRecentTitles(t *testing.T) {
	testCases := map[string]struct {
		seedData []CreateVerseParams
		limit    int
	}{
		"exactly the same number of records as limit": {
			seedData: []CreateVerseParams{
				{Date: "2025-04-28", Title: "Bicepticus 7:12", Verse: "Blessed are the spotters, for they shall inherit the power rack and never drop their bros.", SourceData: "# Bicepticus 7:12 \n\nBlessed are the spotters, for they shall inherit the power rack and never drop their bros."},
				{Date: "2025-04-27", Title: "Gainesis 2:5", Verse: "On the fifth day, the Almighty created protein powder, and He saw that the gains were good.", SourceData: "# Gainesis 2:5 \n\nOn the fifth day, the Almighty created protein powder, and He saw that the gains were good."},
				{Date: "2025-04-26", Title: "Flexodus 3:16", Verse: "And Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'", SourceData: "# Flexodus 3:16 \n\nAnd Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'"},
			},
			limit: 3,
		},

		"fewer records than limit returns all records": {
			seedData: []CreateVerseParams{
				{Date: "2025-04-28", Title: "Bicepticus 7:12", Verse: "Blessed are the spotters, for they shall inherit the power rack and never drop their bros.", SourceData: "# Bicepticus 7:12 \n\nBlessed are the spotters, for they shall inherit the power rack and never drop their bros."},
				{Date: "2025-04-27", Title: "Gainesis 2:5", Verse: "On the fifth day, the Almighty created protein powder, and He saw that the gains were good.", SourceData: "# Gainesis 2:5 \n\nOn the fifth day, the Almighty created protein powder, and He saw that the gains were good."},
				{Date: "2025-04-26", Title: "Flexodus 3:16", Verse: "And Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'", SourceData: "# Flexodus 3:16 \n\nAnd Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'"},
			},
			limit: 5,
		},
		"more records than limit returns the limit": {
			seedData: []CreateVerseParams{
				{Date: "2025-04-28", Title: "Bicepticus 7:12", Verse: "Blessed are the spotters, for they shall inherit the power rack and never drop their bros.", SourceData: "# Bicepticus 7:12 \n\nBlessed are the spotters, for they shall inherit the power rack and never drop their bros."},
				{Date: "2025-04-27", Title: "Gainesis 2:5", Verse: "On the fifth day, the Almighty created protein powder, and He saw that the gains were good.", SourceData: "# Gainesis 2:5 \n\nOn the fifth day, the Almighty created protein powder, and He saw that the gains were good."},
				{Date: "2025-04-26", Title: "Flexodus 3:16", Verse: "And Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'", SourceData: "# Flexodus 3:16 \n\nAnd Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'"},
			},
			limit: 1,
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := setupTestDB(t, ctx)
			defer db.Close()

			seedData(t, db, ctx, tc.seedData)

			titles, err := db.ListRecentTitles(ctx, tc.limit)
			if err != nil {
				t.Fatalf("Expected no error, got: %v", err)
			}

			if len(titles) > tc.limit {
				t.Fatalf("Expected no more than %d titles, got %d", tc.limit, len(titles))
			}

			sliceEnd := tc.limit
			if tc.limit > len(tc.seedData) {
				sliceEnd = len(tc.seedData)
			}

			expectedTitles := extractTitles(t, tc.seedData[:sliceEnd])

			for i, title := range titles {
				if title != expectedTitles[i] {
					t.Fatalf("Expected title %s, got %s", expectedTitles[i], title)
				}
			}
		})
	}
}

func TestDB_ListVerses(t *testing.T) {
	testCases := map[string]struct {
		seedData []CreateVerseParams
	}{
		"list all verses": {
			seedData: []CreateVerseParams{
				{Date: "2025-04-26", Title: "Flexodus 3:16", Verse: "And Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'", SourceData: "# Flexodus 3:16 \n\nAnd Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'"},
				{Date: "2025-04-27", Title: "Gainesis 2:5", Verse: "On the fifth day, the Almighty created protein powder, and He saw that the gains were good.", SourceData: "# Gainesis 2:5 \n\nOn the fifth day, the Almighty created protein powder, and He saw that the gains were good."},
				{Date: "2025-04-28", Title: "Bicepticus 7:12", Verse: "Blessed are the spotters, for they shall inherit the power rack and never drop their bros.", SourceData: "# Bicepticus 7:12 \n\nBlessed are the spotters, for they shall inherit the power rack and never drop their bros."},
			},
		},
		"empty list": {},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := setupTestDB(t, ctx)
			defer db.Close()

			seedData(t, db, ctx, tc.seedData)

			var verses []testVerse
			err := db.ListVerses(ctx, func(date, title, verse string) {
				verses = append(verses, testVerse{
					date:       date,
					title:      title,
					verse:      verse,
					sourceData: "# " + title + " \n\n" + verse,
				})
			}, Desc)
			if err != nil {
				t.Fatalf("Expected no error, got: %v", err)
			}

			if len(verses) != len(tc.seedData) {
				t.Fatalf("Expected %d verses, got %d", len(tc.seedData), len(verses))
			}

			// Verify each verse was returned correctly
			// Map the verses for easier lookup
			verseMap := make(map[string]testVerse)
			for _, v := range verses {
				key := v.date + "-" + v.title
				verseMap[key] = v
			}

			for _, expected := range tc.seedData {
				key := expected.Date + "-" + expected.Title
				actual, found := verseMap[key]
				if !found {
					t.Fatalf("Expected verse not found: %s", key)
				}

				if actual.date != expected.Date || actual.title != expected.Title || actual.verse != expected.Verse {
					t.Fatalf("Verse mismatch for %s. Expected: %+v, Got: %+v", key, expected, actual)
				}
			}
		})
	}
}

func TestDB_GetVerseCount(t *testing.T) {
	testCases := map[string]struct {
		seedData []CreateVerseParams
	}{
		"list all verses": {
			seedData: []CreateVerseParams{
				{Date: "2025-04-26", Title: "Flexodus 3:16", Verse: "And Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'", SourceData: "# Flexodus 3:16 \n\nAnd Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'"},
				{Date: "2025-04-27", Title: "Gainesis 2:5", Verse: "On the fifth day, the Almighty created protein powder, and He saw that the gains were good.", SourceData: "# Gainesis 2:5 \n\nOn the fifth day, the Almighty created protein powder, and He saw that the gains were good."},
				{Date: "2025-04-28", Title: "Bicepticus 7:12", Verse: "Blessed are the spotters, for they shall inherit the power rack and never drop their bros.", SourceData: "# Bicepticus 7:12 \n\nBlessed are the spotters, for they shall inherit the power rack and never drop their bros."},
			},
		},
		"empty list": {},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := setupTestDB(t, ctx)
			defer db.Close()

			seedData(t, db, ctx, tc.seedData)
			c, err := db.GetVerseCount(ctx)
			test.Ok(t, err, "failed to get verse count")
			test.Assert(t, len(tc.seedData) == c, "expected verse count to be %d, got %d", len(tc.seedData), c)
		})
	}
}

func TestDB_GetVerse(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	data := []CreateVerseParams{
		{Date: "2025-04-26", Title: "Flexodus 3:16", Verse: "And Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'", SourceData: "# Flexodus 3:16 \n\nAnd Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'"},
		{Date: "2025-04-27", Title: "Gainesis 2:5", Verse: "On the fifth day, the Almighty created protein powder, and He saw that the gains were good.", SourceData: "# Gainesis 2:5 \n\nOn the fifth day, the Almighty created protein powder, and He saw that the gains were good."},
		{Date: "2025-04-28", Title: "Bicepticus 7:12", Verse: "Blessed are the spotters, for they shall inherit the power rack and never drop their bros.", SourceData: "# Bicepticus 7:12 \n\nBlessed are the spotters, for they shall inherit the power rack and never drop their bros."},
	}
	db := setupTestDB(t, ctx)

	seedData(t, db, ctx, data)

	var r CreateVerseParams
	// verse exists
	err := db.GetVerse(ctx, data[0].Date, func(date, title, verse string) {
		r.Date = date
		r.Title = title
		r.Verse = verse
	})
	test.Ok(t, err, "failed to get verse")
	test.Assert(t, r.Date == data[0].Date, "expected date to be: %+v\n got: %+v", data[0].Date, r.Date)
	test.Assert(t, r.Title == data[0].Title, "expected title to be: %+v\n got: %+v", data[0].Title, r.Title)
	test.Assert(t, r.Verse == data[0].Verse, "expected verse to be: %+v\n got: %+v", data[0].Verse, r.Verse)

	// verse does not exist
	err = db.GetVerse(ctx, "2025-05-04", func(date, title, verse string) {})
	test.Assert(t, errors.Is(err, ErrNoRows), "expected error to be %v, got %v", ErrNoRows, err)
}

func TestDB_VerseExists(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	data := []CreateVerseParams{
		{Date: "2025-04-26", Title: "Flexodus 3:16", Verse: "And Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'", SourceData: "# Flexodus 3:16 \n\nAnd Swoley Moses said: 'Thou shalt not skip leg day, for those who build only their glamour muscles shall dwell in the valley of chicken legs.'"},
		{Date: "2025-04-27", Title: "Gainesis 2:5", Verse: "On the fifth day, the Almighty created protein powder, and He saw that the gains were good.", SourceData: "# Gainesis 2:5 \n\nOn the fifth day, the Almighty created protein powder, and He saw that the gains were good."},
		{Date: "2025-04-28", Title: "Bicepticus 7:12", Verse: "Blessed are the spotters, for they shall inherit the power rack and never drop their bros.", SourceData: "# Bicepticus 7:12 \n\nBlessed are the spotters, for they shall inherit the power rack and never drop their bros."},
	}
	db := setupTestDB(t, ctx)

	seedData(t, db, ctx, data)

	// verse exists
	exists, err := db.VerseExists(ctx, data[0].Date)
	test.Ok(t, err, "failed to check verse existence")
	test.Assert(t, exists, "expected verse to exist")

	// verse does not exists
	exists, err = db.VerseExists(ctx, "2025-05-04")
	test.Ok(t, err, "failed to check verse existence")
	test.Assert(t, !exists, "expected verse to not exist")
}

type testVerse struct {
	date       string
	title      string
	verse      string
	sourceData string
}

func extractTitles(t *testing.T, tv []CreateVerseParams) []string {
	t.Helper()
	titles := make([]string, len(tv))
	for i, v := range tv {
		titles[i] = v.Title
	}
	return titles
}

func seedData(t *testing.T, db DB, ctx context.Context, data []CreateVerseParams) {
	t.Helper()
	for _, v := range data {
		_, err := db.CreateVerse(ctx, v)
		test.Ok(t, err, "failed to create verse")
	}
}
