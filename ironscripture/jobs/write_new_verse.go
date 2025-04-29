package jobs

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/jm96441n/ironscripture/ironscripture/store"
)

type claude interface {
	GetClaudeResponse(ctx context.Context, prompt string) (string, error)
}

type GenerateVerseJob struct {
	db           store.DB
	logger       *slog.Logger
	claudeClient claude
}

func NewGenerateVerseJob(db store.DB, logger *slog.Logger, claudeClient claude) GenerateVerseJob {
	return GenerateVerseJob{
		db:           db,
		logger:       logger.With("component", "generate_verse_job"),
		claudeClient: claudeClient,
	}
}

const prompt = "Can you write me a verse from the Iron Scriptures a religious text about being a meathead at the gym? It should include the chapter and verse number as well as the verse text."

func (j GenerateVerseJob) newVerse(ctx context.Context) error {
	logger := j.logger
	body, err := j.claudeClient.GetClaudeResponse(ctx, prompt)
	if err != nil {
		logger.ErrorContext(ctx, "Error generating message", slog.Any("err", err))
		return err
	}
	dateString := time.Now().Format("2006-01-02")

	title, verse := parseBody(body)

	j.db.CreateVerse(ctx, store.CreateVerseParams{
		Date:  dateString,
		Title: title,
		Verse: verse,
	})

	logger.InfoContext(ctx, "Generated message", slog.String("date", dateString), slog.String("message", body))

	return nil
}

func parseBody(body string) (string, string) {
	lines := strings.Split(body, "\n")
	title, _ := strings.CutPrefix(lines[0], "# ")
	return title, strings.Join(lines[1:], "\n")
}
