package jobs

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/jm96441n/ironscripture/ironscripture/store"
)

const (
	verseSubject = "ironscripture.verses.generate" // For generating new verses
	limit        = 10
)

type claude interface {
	GetClaudeResponse(ctx context.Context, prompt string) (string, error)
}

type socialPoster interface {
	Post(ctx context.Context, text string) error
}

// errInvalidVerseFormat is returned when a response has no title or no verse in
// the format that prompt.txt asks for.
var errInvalidVerseFormat = errors.New("claude response does not match the verse format")

//go:embed prompt.txt
var PromptBytes []byte

type GenerateVerseJob struct {
	db           store.DB
	logger       *slog.Logger
	claudeClient claude
	bluesky      socialPoster
	timeFn       func() time.Time
}

func NewGenerateVerseJob(db store.DB, logger *slog.Logger, claudeClient claude, bluesky socialPoster) GenerateVerseJob {
	return GenerateVerseJob{
		db:           db,
		logger:       logger.With("component", "generate_verse_job"),
		claudeClient: claudeClient,
		bluesky:      bluesky,
		timeFn:       time.Now,
	}
}

func (j GenerateVerseJob) Subject() string {
	return verseSubject
}

func (j GenerateVerseJob) Run(ctx context.Context, _ []byte) error {
	logger := j.logger
	dateString := j.timeFn().Format("2006-01-02")

	exists, err := j.db.VerseExists(ctx, dateString)
	if err != nil {
		logger.ErrorContext(ctx, "Error checking verse existence", slog.Any("err", err))
		return err
	}

	if exists {
		logger.InfoContext(ctx, "Verse already exists for date", slog.String("date", dateString))
		return nil
	}

	prompt := string(PromptBytes)
	recentTitles, err := j.db.ListRecentTitles(ctx, 10)
	if err != nil {
		logger.ErrorContext(ctx, "Error listing recent titles", slog.Any("err", err))
		// ensure that the variable doesn't have garbage data
		recentTitles = []string{}
	}

	body, err := j.claudeClient.GetClaudeResponse(context.Background(), fmt.Sprintf(prompt, strings.Join(recentTitles, ",")))
	if err != nil {
		logger.ErrorContext(ctx, "Error generating message", slog.Any("err", err))
		return err
	}

	title, verse, err := parseBody(body)
	if err != nil {
		logger.ErrorContext(ctx, "Error parsing message", slog.Any("err", err), slog.String("message", body))
		return err
	}

	err = j.db.CreateVerse(ctx, store.CreateVerseParams{
		Date:       dateString,
		Title:      title,
		Verse:      verse,
		SourceData: body,
	})
	if err != nil {
		logger.ErrorContext(ctx, "Error creating verse", slog.Any("err", err))
		return err
	}

	logger.InfoContext(ctx, "Generated message", slog.String("date", dateString), slog.String("message", body))

	// Post to Bluesky
	if j.bluesky != nil {
		// Format post with title and verse, ensuring the URL is properly separated for facet parsing
		linkURL := fmt.Sprintf("https://ironscripture.com/verse/%s", dateString)
		postContent := fmt.Sprintf("%s\n%s\nRead more at %s",
			title,
			verse,
			linkURL) // Make sure the URL is a separate token for facet detection

		if err := j.bluesky.Post(ctx, postContent); err != nil {
			logger.ErrorContext(ctx, "Error posting to Bluesky", slog.Any("err", err))
			// Don't return the error, as we don't want to fail the job if social posting fails
		} else {
			logger.InfoContext(ctx, "Posted to Bluesky", slog.String("date", dateString), slog.String("title", title))
		}
	}

	return nil
}

func parseBody(body string) (string, string, error) {
	body = extractText(body)
	lines := strings.Split(body, "\n")
	title := strings.TrimSpace(strings.TrimPrefix(lines[0], "# "))
	verse := strings.TrimSpace(strings.Join(lines[1:], "\n"))
	if title == "" || verse == "" {
		return "", "", errInvalidVerseFormat
	}
	return title, verse, nil
}

var contentRegex = regexp.MustCompile(`(?m)^# [\s|\S]*\n\n[\s|\S]*`)

// extractText drops any text before the first line that starts with "# "
func extractText(body string) string {
	return contentRegex.FindString(body)
}
