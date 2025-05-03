package jobs

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jm96441n/ironscripture/ironscripture/store"
)

const verseSubject = "ironscripture.verses.generate" // For generating new verses

type claude interface {
	GetClaudeResponse(ctx context.Context, prompt string) (string, error)
}

//go:embed prompt.txt
var PromptBytes []byte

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

func (j GenerateVerseJob) Subject() string {
	return verseSubject
}

func (j GenerateVerseJob) Run(ctx context.Context, _ []byte) error {
	logger := j.logger
	prompt := string(PromptBytes)
	recentTitles, err := j.db.ListRecentTitles(ctx, 10)
	if err != nil {
		logger.ErrorContext(ctx, "Error listing recent titles", slog.Any("err", err))
	}

	body, err := j.claudeClient.GetClaudeResponse(context.Background(), fmt.Sprintf(prompt, strings.Join(recentTitles, ",")))
	if err != nil {
		logger.ErrorContext(ctx, "Error generating message", slog.Any("err", err))
		return err
	}
	dateString := time.Now().Format("2006-01-02")

	title, verse := parseBody(body)

	j.db.CreateVerse(ctx, store.CreateVerseParams{
		Date:       dateString,
		Title:      title,
		Verse:      verse,
		SourceData: body,
	})

	logger.InfoContext(ctx, "Generated message", slog.String("date", dateString), slog.String("message", body))

	return nil
}

func parseBody(body string) (string, string) {
	lines := strings.Split(body, "\n")
	title, _ := strings.CutPrefix(lines[0], "# ")
	return title, strings.Join(lines[1:], "\n")
}
