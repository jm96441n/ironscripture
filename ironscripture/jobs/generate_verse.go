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

	"github.com/jm96441n/ironscripture/ironscripture"
	"github.com/jm96441n/ironscripture/ironscripture/store"
)

const (
	verseSubject = "ironscripture.verses.generate" // For generating new verses
	limit        = 10

	maxGenerateAttempts = 3
	defaultRetryDelay   = 5 * time.Second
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
	retryDelay   time.Duration // wait before the second attempt, doubled for each later one
}

func NewGenerateVerseJob(db store.DB, logger *slog.Logger, claudeClient claude, bluesky socialPoster) GenerateVerseJob {
	return GenerateVerseJob{
		db:           db,
		logger:       logger.With("component", "generate_verse_job"),
		claudeClient: claudeClient,
		bluesky:      bluesky,
		timeFn:       time.Now,
		retryDelay:   defaultRetryDelay,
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

	generated, exists, err := j.generateWithRetry(ctx, dateString, fmt.Sprintf(prompt, strings.Join(recentTitles, ",")))
	if err != nil {
		logger.ErrorContext(ctx, "Error generating verse", slog.Any("err", err))
		return err
	}

	if exists {
		logger.InfoContext(ctx, "Verse was saved by another run", slog.String("date", dateString))
		return nil
	}

	created, err := j.db.CreateVerse(ctx, store.CreateVerseParams{
		Date:       dateString,
		Title:      generated.title,
		Verse:      generated.verse,
		SourceData: generated.source,
	})
	if err != nil {
		logger.ErrorContext(ctx, "Error creating verse", slog.Any("err", err))
		return err
	}

	// The post links to the saved verse, so don't post a different one.
	if !created {
		logger.InfoContext(ctx, "Verse was saved by another run", slog.String("date", dateString))
		return nil
	}

	logger.InfoContext(ctx, "Generated message", slog.String("date", dateString), slog.String("message", generated.source))

	// Post to Bluesky
	if j.bluesky != nil {
		// Format post with title and verse, ensuring the URL is properly separated for facet parsing
		linkURL := fmt.Sprintf("https://ironscripture.com/verse/%s", dateString)
		postContent := fmt.Sprintf("%s\n%s\nRead more at %s",
			generated.title,
			generated.verse,
			linkURL) // Make sure the URL is a separate token for facet detection

		if err := j.bluesky.Post(ctx, postContent); err != nil {
			logger.ErrorContext(ctx, "Error posting to Bluesky", slog.Any("err", err))
			// Don't return the error, as we don't want to fail the job if social posting fails
		} else {
			logger.InfoContext(ctx, "Posted to Bluesky", slog.String("date", dateString), slog.String("title", generated.title))
		}
	}

	return nil
}

type generatedVerse struct {
	title  string
	verse  string
	source string // the full response
}

// generateWithRetry asks Claude for a verse, trying again if the response is
// rejected. Other errors are returned at once because the SDK already retries
// transient API failures. It reports true if another run saved a verse for the
// date while it was waiting to retry.
func (j GenerateVerseJob) generateWithRetry(ctx context.Context, dateString, prompt string) (generatedVerse, bool, error) {
	delay := j.retryDelay
	for attempt := 1; ; attempt++ {
		generated, err := j.generate(ctx, prompt)
		if err == nil {
			return generated, false, nil
		}

		if !errors.Is(err, ironscripture.ErrResponseRejected) && !errors.Is(err, errInvalidVerseFormat) {
			return generatedVerse{}, false, err
		}

		if attempt == maxGenerateAttempts {
			return generatedVerse{}, false, fmt.Errorf("no usable response after %d attempts: %w", attempt, err)
		}

		j.logger.WarnContext(ctx, "Claude response rejected, retrying",
			slog.Any("err", err),
			slog.Int("attempt", attempt),
			slog.Duration("delay", delay))

		if waitErr := wait(ctx, delay); waitErr != nil {
			return generatedVerse{}, false, fmt.Errorf("stopped retrying: %w: %w", waitErr, err)
		}
		delay *= 2

		exists, existsErr := j.db.VerseExists(ctx, dateString)
		if existsErr != nil {
			return generatedVerse{}, false, fmt.Errorf("checking verse existence before retrying: %w: %w", existsErr, err)
		}
		if exists {
			return generatedVerse{}, true, nil
		}
	}
}

// generate makes one request to Claude and parses the response.
func (j GenerateVerseJob) generate(ctx context.Context, prompt string) (generatedVerse, error) {
	body, err := j.claudeClient.GetClaudeResponse(ctx, prompt)
	if err != nil {
		return generatedVerse{}, err
	}

	title, verse, err := parseBody(body)
	if err != nil {
		j.logger.ErrorContext(ctx, "Error parsing message", slog.Any("err", err), slog.String("message", body))
		return generatedVerse{}, err
	}

	return generatedVerse{title: title, verse: verse, source: body}, nil
}

// wait blocks for d, or until ctx is done, in which case it returns ctx's error.
func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
	case <-timer.C:
	}
	// Both may be ready, and no attempt should start once ctx is done.
	return ctx.Err()
}

// titleRegex matches a heading that has a chapter name, or at least one letter,
// before a chapter:verse reference, and captures the text after the marker.
var titleRegex = regexp.MustCompile(`(?m)^# (.*\pL.*\d+:\d+)`)

// parseBody returns the title and verse from a response in the format that
// prompt.txt asks for. The title is the first heading with a chapter name and a
// chapter:verse reference. It ignores text before the title, including other
// headings, and everything from the first code fence after it, because the
// response may be fenced like the examples in the prompt. The title must be
// followed directly by a blank line.
func parseBody(body string) (string, string, error) {
	match := titleRegex.FindStringSubmatchIndex(body)
	if match == nil {
		return "", "", errInvalidVerseFormat
	}
	text, _, _ := strings.Cut(body[match[2]:], "```")

	title, verse, found := strings.Cut(text, "\n\n")
	if !found || strings.Contains(title, "\n") {
		return "", "", errInvalidVerseFormat
	}

	title, verse = strings.TrimSpace(title), strings.TrimSpace(verse)
	if verse == "" {
		return "", "", errInvalidVerseFormat
	}
	return title, verse, nil
}
