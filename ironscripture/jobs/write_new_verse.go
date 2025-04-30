package jobs

import (
	"context"
	"fmt"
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

const prompt = `
Can you write me a verse from the Iron Scriptures a religious text about being a meathead at the gym? It should include the chapter and verse number as well as the verse text.
Chose from one of the chapters below and use the theme that is listed with it, the chapters under the "Old Testament" header should be done in the style of the Old Testament of the
Bible and the ones under the "New Testament" header should be done in the style of the New Testament of the Bible. The chapters are:
"""
Old Testament
- Genesis of Gains - The creation of the first gym and the founding principles of exercise
- Exodumbbell - The journey from weakness to strength
- Leviticus of Lifts - The proper form and technique laws
- Numbers of Nutrition - Counting macros and nutritional guidelines
- Deuteronomy of Discipline - Second telling of the commandments of consistency
- The Book of Broshua - Conquering plateaus and claiming new PRs
- Flexodus - The exodus from dad bod to six-pack
- Reps - The cycle of resistance and growth
- First Kings of the Kettlebell - The reign of the functional training monarchs
- Second Kings of the Kettlebell - The continuation of functional strength rulers
- Ironicles - The complete history of weightlifting
- Psalms of the Pump - Poetic praise for the sacred feeling of muscle engagement
- Proverbs of Protein - Wisdom about nutrition and recovery
- Ecclesiastes of Endurance - Reflections on the long journey of fitness
New Testament
- The Gospel According to Swoluke - The teachings of the messiah of muscle
- The Gospel According to Mass - The bulking philosophy
- The Gospel According to Clark - The cutting philosophy
- The Gospel According to Bro-hn - The balance of strength and aesthetics
- Acts of the Spotters - Stories of those who support others on their journey
- Quadrinthians - Letters to the leg day faithful
- Delts - Guidance for shoulder development
- Philippians of Fitness - Joy in the journey of physical development
- Colossians of Cardio - Endurance training principles
- Thighsalonians - Dedicated to leg development
- Abdominations - The sacred scrolls of core strength
- Treadmilus - Wisdom for the cardio faithful
- Hebrews of HIIT - High Intensity Interval Training principles
- Gains of James - Practical advice for real-world muscle building
- Revelation of Recovery - The importance of rest and regeneration
- Lamentations of Leg Day - Sacred suffering of the lower body faithful
"""

  When returning the text return it in the following format:
"""
# Chapter and Verse Numbers
Verse Text
"""
the recent chapters you chose were: %q so weight the others more heavily
`

func (j GenerateVerseJob) newVerse(ctx context.Context) error {
	logger := j.logger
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
