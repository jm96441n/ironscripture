package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jm96441n/ironscripture/ironscripture"
	"github.com/jm96441n/ironscripture/ironscripture/store"
	"github.com/jm96441n/ironscripture/migrations"
	"github.com/jm96441n/ironscripture/test"
)

func TestGenerateVerseJob_Run_Success(t *testing.T) {
	ctx := t.Context()
	testCases := map[string]struct {
		existingVerses   []store.CreateVerseParams
		claudeResponse   string
		verseCountChange int
		expectedRecord   ironscripture.Verse
		timeFn           func() time.Time
	}{
		"verse with date does not exist": {
			existingVerses:   buildVerses(t, limit, "2025-05-23"),
			verseCountChange: 1,
			claudeResponse:   "# Flexodus 3:16\n\nThis is the text of the verse",
			timeFn: func() time.Time {
				tm, err := time.Parse("2006-01-02", "2025-05-24")
				test.Ok(t, err, "failed to parse time")
				return tm
			},
			expectedRecord: ironscripture.Verse{
				Date:  "2025-05-24",
				Title: "Flexodus 3:16",
				Verse: "This is the text of the verse",
			},
		},
		"verse with date exists, no new verse created": {
			existingVerses:   buildVerses(t, limit, "2025-05-23"),
			verseCountChange: 0,
			claudeResponse:   "# Flexodus 3:16\n\nThis is the text of the verse",
			timeFn: func() time.Time {
				tm, err := time.Parse("2006-01-02", "2025-05-23")
				test.Ok(t, err, "failed to parse time")
				return tm
			},
		},
		"we properly escape the verse text when claude adds extra text to the beginning": {
			existingVerses:   buildVerses(t, limit, "2025-05-23"),
			verseCountChange: 1,
			claudeResponse:   "Let me create a response for you\n# Flexodus 3:16\n\nThis is the text of the verse",
			timeFn: func() time.Time {
				tm, err := time.Parse("2006-01-02", "2025-05-24")
				test.Ok(t, err, "failed to parse time")
				return tm
			},
			expectedRecord: ironscripture.Verse{
				Date:  "2025-05-24",
				Title: "Flexodus 3:16",
				Verse: "This is the text of the verse",
			},
		},
		"a heading marker in the middle of a line before the heading is dropped": {
			existingVerses:   buildVerses(t, limit, "2025-05-23"),
			verseCountChange: 1,
			claudeResponse:   "Here is set # 1 for you:\n\n# T 1:1\n\nBody",
			timeFn: func() time.Time {
				tm, err := time.Parse("2006-01-02", "2025-05-24")
				test.Ok(t, err, "failed to parse time")
				return tm
			},
			expectedRecord: ironscripture.Verse{
				Date:  "2025-05-24",
				Title: "T 1:1",
				Verse: "Body",
			},
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, logger, claude, bluesky := setupMocksForSuccessCase(t, ctx, tc.claudeResponse)
			t.Cleanup(func() {
				test.Ok(t, db.Close(), "failed to close db")
			})

			seed(t, ctx, db, tc.existingVerses)

			originalVerseCount, err := db.GetVerseCount(ctx)
			test.Ok(t, err, "failed to get verse count")

			j := NewGenerateVerseJob(db, logger, claude, bluesky)
			j.timeFn = tc.timeFn

			test.Ok(t, j.Run(ctx, nil), "failed to run job")

			currentVerseCount, err := db.GetVerseCount(ctx)
			test.Ok(t, err, "failed to get verse count")

			test.Assert(t, currentVerseCount == originalVerseCount+tc.verseCountChange, "expected verse count to change by %d, got %d", tc.verseCountChange, currentVerseCount-originalVerseCount)

			if tc.verseCountChange > 0 {
				dateString := tc.timeFn().Format("2006-01-02")
				var newRecord ironscripture.Verse
				err := db.GetVerse(ctx, dateString, func(date string, title string, verse string) {
					newRecord.Date = date
					newRecord.Title = title
					newRecord.Verse = verse
				})
				test.Ok(t, err, "failed to get verse")
				test.Assert(t, tc.expectedRecord == newRecord, fmt.Sprintf("got different records, want: %+v\ngot: %+v", tc.expectedRecord, newRecord))
			}
		})
	}
}

func TestGenerateVerseJob_Run_ClaudeError(t *testing.T) {
	ctx := t.Context()
	db, logger, claude, bluesky := setupMocksForSuccessCase(t, ctx, "")
	t.Cleanup(func() {
		test.Ok(t, db.Close(), "failed to close db")
	})

	errClaude := errors.New("claude API is unavailable")
	calls := 0
	claude.getClaudeResponseFunc = func(ctx context.Context, prompt string) (string, error) {
		calls++
		return "", errClaude
	}
	posts := 0
	bluesky.postFunc = func(ctx context.Context, text string) error {
		posts++
		return nil
	}

	err := NewGenerateVerseJob(db, logger, claude, bluesky).Run(ctx, nil)
	test.Assert(t, errors.Is(err, errClaude), "expected the claude error, got %v", err)
	test.Assert(t, calls == 1, "expected 1 call to claude, got %d", calls)

	verseCount, err := db.GetVerseCount(ctx)
	test.Ok(t, err, "failed to get verse count")
	test.Assert(t, verseCount == 0, "expected no verse to be saved, got %d", verseCount)
	test.Assert(t, posts == 0, "expected no post to Bluesky, got %d", posts)
}

func TestGenerateVerseJob_Run_PassesContextToClaude(t *testing.T) {
	db, logger, claude, bluesky := setupMocksForSuccessCase(t, t.Context(), "")
	t.Cleanup(func() {
		test.Ok(t, db.Close(), "failed to close db")
	})

	type ctxKey struct{}
	ctx, cancel := context.WithCancel(context.WithValue(t.Context(), ctxKey{}, "job"))
	defer cancel()

	var gotValue any
	var gotErr error
	claude.getClaudeResponseFunc = func(ctx context.Context, _ string) (string, error) {
		cancel()
		gotValue, gotErr = ctx.Value(ctxKey{}), ctx.Err()
		return "", gotErr
	}

	err := NewGenerateVerseJob(db, logger, claude, bluesky).Run(ctx, nil)
	test.Assert(t, gotValue == "job", "expected claude to get the job's context values, got %v", gotValue)
	test.Assert(t, errors.Is(gotErr, context.Canceled), "expected cancelling the job to cancel the claude request, got %v", gotErr)
	test.Assert(t, errors.Is(err, context.Canceled), "expected a cancelled error, got %v", err)
}

func TestGenerateVerseJob_Run_RetriesRejectedResponse(t *testing.T) {
	const (
		validResponse   = "# T 1:1\n\nBody"
		invalidResponse = "I cannot do that."
	)
	errRejected := fmt.Errorf("%w: no text", ironscripture.ErrResponseRejected)
	errPost := errors.New("bluesky is unavailable")

	type response struct {
		body string
		err  error
	}
	testCases := map[string]struct {
		responses []response // the last one repeats
		postErr   error
		wantErr   error
		wantCalls int
		wantSaved bool
	}{
		"rejected by the client, then valid": {
			responses: []response{{err: errRejected}, {body: validResponse}},
			wantCalls: 2,
			wantSaved: true,
		},
		"invalid format, then valid": {
			responses: []response{{body: invalidResponse}, {body: validResponse}},
			wantCalls: 2,
			wantSaved: true,
		},
		"valid on the last attempt": {
			responses: []response{{err: errRejected}, {body: invalidResponse}, {body: validResponse}},
			wantCalls: 3,
			wantSaved: true,
		},
		"always rejected by the client": {
			responses: []response{{err: errRejected}},
			wantErr:   ironscripture.ErrResponseRejected,
			wantCalls: 3,
		},
		"always an invalid format": {
			responses: []response{{body: invalidResponse}},
			wantErr:   errInvalidVerseFormat,
			wantCalls: 3,
		},
		"failed post is not retried": {
			responses: []response{{err: errRejected}, {body: validResponse}},
			postErr:   errPost,
			wantCalls: 2,
			wantSaved: true,
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			db, logger, claude, bluesky := setupMocksForSuccessCase(t, ctx, "")
			t.Cleanup(func() {
				test.Ok(t, db.Close(), "failed to close db")
			})

			calls := 0
			claude.getClaudeResponseFunc = func(context.Context, string) (string, error) {
				r := tc.responses[min(calls, len(tc.responses)-1)]
				calls++
				return r.body, r.err
			}
			posts := 0
			bluesky.postFunc = func(context.Context, string) error {
				posts++
				return tc.postErr
			}

			j := NewGenerateVerseJob(db, logger, claude, bluesky)
			j.retryDelay = time.Millisecond
			err := j.Run(ctx, nil)
			test.Assert(t, errors.Is(err, tc.wantErr), "expected error %v, got %v", tc.wantErr, err)
			test.Assert(t, calls == tc.wantCalls, "expected %d calls to claude, got %d", tc.wantCalls, calls)

			want := 0
			if tc.wantSaved {
				want = 1
			}
			verseCount, err := db.GetVerseCount(ctx)
			test.Ok(t, err, "failed to get verse count")
			test.Assert(t, verseCount == want, "expected %d saved verses, got %d", want, verseCount)
			test.Assert(t, posts == want, "expected %d posts to Bluesky, got %d", want, posts)
		})
	}
}

func TestGenerateVerseJob_Run_CancelledDuringBackoff(t *testing.T) {
	db, logger, claude, bluesky := setupMocksForSuccessCase(t, t.Context(), "")
	t.Cleanup(func() {
		test.Ok(t, db.Close(), "failed to close db")
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	claude.getClaudeResponseFunc = func(context.Context, string) (string, error) {
		calls++
		time.AfterFunc(20*time.Millisecond, cancel)
		return "", ironscripture.ErrResponseRejected
	}
	posts := 0
	bluesky.postFunc = func(context.Context, string) error {
		posts++
		return nil
	}

	j := NewGenerateVerseJob(db, logger, claude, bluesky)
	j.retryDelay = time.Minute
	start := time.Now()
	err := j.Run(ctx, nil)
	elapsed := time.Since(start)

	test.Assert(t, elapsed < 10*time.Second, "expected the job to stop promptly, took %s", elapsed)
	test.Assert(t, errors.Is(err, context.Canceled), "expected a cancelled error, got %v", err)
	test.Assert(t, errors.Is(err, ironscripture.ErrResponseRejected), "expected the last rejection, got %v", err)
	test.Assert(t, calls == 1, "expected 1 call to claude, got %d", calls)
	test.Assert(t, posts == 0, "expected no post to Bluesky, got %d", posts)
}

func TestGenerateVerseJob_Run_VerseSavedDuringBackoff(t *testing.T) {
	ctx := t.Context()
	db, logger, claude, bluesky := setupMocksForSuccessCase(t, ctx, "")
	t.Cleanup(func() {
		test.Ok(t, db.Close(), "failed to close db")
	})

	calls := 0
	claude.getClaudeResponseFunc = func(context.Context, string) (string, error) {
		calls++
		if calls > 1 {
			return "# T 1:1\n\nBody", nil
		}
		// Stands in for another run that saves a verse before this one retries.
		_, err := db.CreateVerse(ctx, store.CreateVerseParams{Date: "2025-05-24", Title: "Other 1:1", Verse: "Other body"})
		test.Ok(t, err, "failed to create verse")
		return "", ironscripture.ErrResponseRejected
	}
	posts := 0
	bluesky.postFunc = func(context.Context, string) error {
		posts++
		return nil
	}

	j := NewGenerateVerseJob(db, logger, claude, bluesky)
	j.retryDelay = time.Millisecond
	j.timeFn = func() time.Time { return time.Date(2025, 5, 24, 0, 0, 0, 0, time.UTC) }
	test.Ok(t, j.Run(ctx, nil), "failed to run job")

	var gotTitle string
	err := db.GetVerse(ctx, "2025-05-24", func(_, title, _ string) { gotTitle = title })
	test.Ok(t, err, "failed to get verse")
	test.Assert(t, gotTitle == "Other 1:1", "expected the other run's verse to be kept, got %q", gotTitle)
	test.Assert(t, calls == 1, "expected 1 call to claude, got %d", calls)
	test.Assert(t, posts == 0, "expected no post to Bluesky, got %d", posts)
}

func TestGenerateVerseJob_Run_VerseSavedDuringRequest(t *testing.T) {
	ctx := t.Context()
	db, logger, claude, bluesky := setupMocksForSuccessCase(t, ctx, "")
	t.Cleanup(func() {
		test.Ok(t, db.Close(), "failed to close db")
	})

	claude.getClaudeResponseFunc = func(context.Context, string) (string, error) {
		// Stands in for another run that saves a verse while this request is in flight.
		_, err := db.CreateVerse(ctx, store.CreateVerseParams{Date: "2025-05-24", Title: "Other 1:1", Verse: "Other body"})
		test.Ok(t, err, "failed to create verse")
		return "# T 1:1\n\nBody", nil
	}
	posts := 0
	bluesky.postFunc = func(context.Context, string) error {
		posts++
		return nil
	}

	j := NewGenerateVerseJob(db, logger, claude, bluesky)
	j.timeFn = func() time.Time { return time.Date(2025, 5, 24, 0, 0, 0, 0, time.UTC) }
	test.Ok(t, j.Run(ctx, nil), "failed to run job")

	var gotTitle string
	err := db.GetVerse(ctx, "2025-05-24", func(_, title, _ string) { gotTitle = title })
	test.Ok(t, err, "failed to get verse")
	test.Assert(t, gotTitle == "Other 1:1", "expected the other run's verse to be kept, got %q", gotTitle)
	test.Assert(t, posts == 0, "expected no post to Bluesky, got %d", posts)
}

func TestGenerateVerseJob_Run_InvalidFormat(t *testing.T) {
	testCases := map[string]string{
		"no heading marker":           "Flexodus 3:16\n\nThis is the text of the verse",
		"no blank line":               "# Flexodus 3:16\nThis is the text of the verse",
		"no verse":                    "# Flexodus 3:16\n\n",
		"whitespace verse":            "# Flexodus 3:16\n\n \t\n",
		"whitespace title":            "#  \n\nThis is the text of the verse",
		"heading marker with no text": "#\n\nThis is the text of the verse\n\nThis is more text",
		"heading marker mid-line":     "I cannot do that. Use set # 3 instead.\n\nSorry",
		"only a fence as the verse":   "# T 1:1\n\n```",
		"fenced with no verse":        "```\n# T 1:1\n\n```\n\nLet me know!",
		"blank line only after verse": "# T 1:1\nBody\n\nMore body",
		"later heading is not used":   "# T 1:1\nBody\n\n# Notes\n\nThis is not a verse",
		"refusal under a heading":     "# Note\n\nI can't do that",
		"no chapter name":             "# 1:1\n\nBody",
		"no chapter name, bold":       "# **1:1**\n\nBody",
		"reference below the heading": "# Note\n\nI can't write T 1:1",
	}

	for name, response := range testCases {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			db, logger, claude, bluesky := setupMocksForSuccessCase(t, ctx, response)
			t.Cleanup(func() {
				test.Ok(t, db.Close(), "failed to close db")
			})
			posts := 0
			bluesky.postFunc = func(ctx context.Context, text string) error {
				posts++
				return nil
			}

			j := NewGenerateVerseJob(db, logger, claude, bluesky)
			j.retryDelay = time.Millisecond
			err := j.Run(ctx, nil)
			test.Assert(t, errors.Is(err, errInvalidVerseFormat), "expected an invalid format error, got %v", err)

			verseCount, err := db.GetVerseCount(ctx)
			test.Ok(t, err, "failed to get verse count")
			test.Assert(t, verseCount == 0, "expected no verse to be saved, got %d", verseCount)
			test.Assert(t, posts == 0, "expected no post to Bluesky, got %d", posts)
		})
	}
}

func TestGenerateVerseJob_Run_ParsesResponse(t *testing.T) {
	testCases := map[string]struct {
		response string
		title    string
		verse    string
	}{
		"fenced":                          {"```\n# T 1:1\n\nBody\n```", "T 1:1", "Body"},
		"fenced with trailing chat":       {"```markdown\n# T 1:1\n\nBody\n```\n\nLet me know!", "T 1:1", "Body"},
		"fenced with leading chat":        {"Here you go:\n\n```\n# T 1:1\n\nBody\n```", "T 1:1", "Body"},
		"closing fence on the verse line": {"```\n# T 1:1\n\nBody```", "T 1:1", "Body"},
		"verse with paragraphs":           {"```\n# T 1:1\n\nBody\n\nMore body\n```", "T 1:1", "Body\n\nMore body"},
		"heading before the title":        {"# Today's verse\n\n# T 1:1\n\nBody", "T 1:1", "Body"},
		"heading before a fenced title":   {"# Today's verse\n\n```\n# T 1:1\n\nBody\n```", "T 1:1", "Body"},
		"verse range":                     {"# T 1:5-6\n\nBody", "T 1:5-6", "Body"},
		"verse range with an en dash":     {"# T 1:5–6\n\nBody", "T 1:5–6", "Body"},
		"bold title":                      {"# **T 1:1**\n\nBody", "**T 1:1**", "Body"},
		"text after the reference":        {"# T 1:1 (The Pump)\n\nBody", "T 1:1 (The Pump)", "Body"},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			db, logger, claude, bluesky := setupMocksForSuccessCase(t, ctx, tc.response)
			t.Cleanup(func() {
				test.Ok(t, db.Close(), "failed to close db")
			})
			var posts []string
			bluesky.postFunc = func(ctx context.Context, text string) error {
				posts = append(posts, text)
				return nil
			}

			j := NewGenerateVerseJob(db, logger, claude, bluesky)
			j.timeFn = func() time.Time { return time.Date(2025, 5, 24, 0, 0, 0, 0, time.UTC) }
			test.Ok(t, j.Run(ctx, nil), "failed to run job")

			var gotTitle, gotVerse string
			err := db.GetVerse(ctx, "2025-05-24", func(_, title, verse string) {
				gotTitle, gotVerse = title, verse
			})
			test.Ok(t, err, "failed to get verse")
			test.Assert(t, gotTitle == tc.title, "unexpected title %q", gotTitle)
			test.Assert(t, gotVerse == tc.verse, "unexpected verse %q", gotVerse)

			wantPost := tc.title + "\n" + tc.verse + "\nRead more at https://ironscripture.com/verse/2025-05-24"
			test.Assert(t, len(posts) == 1 && posts[0] == wantPost, "unexpected posts %q", posts)
		})
	}
}

func TestPromptExampleMatchesFormat(t *testing.T) {
	_, rest, found := strings.Cut(string(PromptBytes), "## Example Verse:\n```\n")
	test.Assert(t, found, "expected the prompt to have an example verse")
	example, _, found := strings.Cut(rest, "\n```")
	test.Assert(t, found, "expected the example verse to be fenced")

	title, verse, err := parseBody(example)
	test.Ok(t, err, "failed to parse the example verse")
	test.Assert(t, title == "Genesis of Gains 1:5", "unexpected example title %q", title)
	test.Assert(t, strings.HasPrefix(verse, "\"And Brodin looked"), "unexpected example verse %q", verse)
}

func buildVerses(t *testing.T, n int, endDate string) []store.CreateVerseParams {
	t.Helper()
	tm, err := time.Parse("2006-01-02", endDate)
	test.Ok(t, err, "failed to parse time")
	verses := make([]store.CreateVerseParams, 0, n)
	for day := range n {
		currentDate := tm.AddDate(0, 0, -day)
		dateString := currentDate.Format("2006-01-02")
		verses = append(verses, store.CreateVerseParams{
			Date:       dateString,
			Title:      fmt.Sprintf("Flexodus %d:%d", day, day),
			Verse:      "This is a verse",
			SourceData: fmt.Sprintf("# %s\n\nThis is a verse", fmt.Sprintf("Flexodus %d:%d", day, day)),
		})
	}
	return verses
}

func seed(t *testing.T, ctx context.Context, db store.DB, verses []store.CreateVerseParams) {
	for _, v := range verses {
		_, err := db.CreateVerse(ctx, v)
		test.Ok(t, err, "failed to create verse")
	}
}

func setupTestDB(t *testing.T, ctx context.Context, logger *slog.Logger) store.DB {
	t.Helper()
	db, err := store.NewDB(ctx, logger, ":memory:")
	test.Ok(t, err, "failed to create test db")

	err = db.RunMigrations(ctx, logger, migrations.MigrationsFS)
	test.Ok(t, err, "failed to run migrations")

	return db
}

func setupMocksForSuccessCase(t *testing.T, ctx context.Context, claudeResponse string) (store.DB, *slog.Logger, mockClaude, mockSocialPoster) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	db := setupTestDB(t, ctx, logger)

	mClaude := mockClaude{
		t: t,
		getClaudeResponseFunc: func(ctx context.Context, prompt string) (string, error) {
			return claudeResponse, nil
		},
	}

	bsky := mockSocialPoster{
		t: t,
		postFunc: func(ctx context.Context, text string) error {
			return nil
		},
	}

	return db, logger, mClaude, bsky
}

type mockClaude struct {
	t                     *testing.T
	getClaudeResponseFunc func(ctx context.Context, prompt string) (string, error)
}

func (m mockClaude) GetClaudeResponse(ctx context.Context, prompt string) (string, error) {
	if m.getClaudeResponseFunc == nil {
		m.t.Fatal(m.t, "mockClaude.GetClaudeResponse not implemented")
	}
	return m.getClaudeResponseFunc(ctx, prompt)
}

type mockSocialPoster struct {
	t        *testing.T
	postFunc func(ctx context.Context, text string) error
}

func (m mockSocialPoster) Post(ctx context.Context, text string) error {
	if m.postFunc == nil {
		m.t.Fatal(m.t, "mockSocialPoster.Post not implemented")
	}
	return m.postFunc(ctx, text)
}
