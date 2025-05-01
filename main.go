package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"time"

	"github.com/jm96441n/ironscripture/ironscripture"
	srv "github.com/jm96441n/ironscripture/ironscripture/http"
	"github.com/jm96441n/ironscripture/ironscripture/jobs"
	"github.com/jm96441n/ironscripture/ironscripture/store"
	"github.com/jm96441n/ironscripture/metrics"
	"github.com/jm96441n/ironscripture/migrations"
	"github.com/jm96441n/ironscripture/ui"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"golang.org/x/sync/errgroup"
	_ "modernc.org/sqlite"
)

func logLevelFromString(level string) slog.Level {
	switch level {
	case "ERROR":
		return slog.LevelError
	case "WARN":
		return slog.LevelWarn
	case "DEBUG":
		return slog.LevelDebug
	default:
		return slog.LevelInfo
	}
}

func main() {
	ctx := context.Background()
	level := logLevelFromString(os.Getenv("LOG_LEVEL"))
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	var version string

	buildInfo, ok := debug.ReadBuildInfo()
	if !ok {
		logger.ErrorContext(ctx, "Error reading build info")
		os.Exit(1)
	}

	for _, setting := range buildInfo.Settings {
		if setting.Key == "vcs.revision" {
			logger.InfoContext(ctx, "Git version", slog.Any("vcs.revision", setting.Value))
			version = setting.Value
			break
		}
	}

	if version == "" {
		slog.Error("Could not find version in buildinfo")
	}

	collectorEndpoint := os.Getenv("COLLECTOR_ENDPOINT")
	if collectorEndpoint == "" {
		logger.ErrorContext(ctx, "COLLECTOR_ENDPOINT is not set")
		os.Exit(1)
	}

	telemetry, err := metrics.NewTelemetry(ctx, metrics.Config{
		ServiceName:       "ironscripture",
		ServiceVersion:    version,
		Enabled:           true,
		CollectorEndpoint: collectorEndpoint,
		LogLevel:          level,
	})
	if err != nil {
		logger.ErrorContext(ctx, "Error building telemetry", slog.Any("err", err))
		os.Exit(1)
	}

	defer telemetry.Shutdown(ctx)

	logger = telemetry.Logger()
	logger.Info("successfully setup otel")

	err = os.MkdirAll("/appdata", 0755)
	if err != nil {
		logger.ErrorContext(ctx, "Error creating data directory", slog.Any("err", err))
		os.Exit(1)
	}

	db, err := store.NewDB(ctx, logger, "/appdata/ironscripture.db")
	if err != nil {
		logger.ErrorContext(ctx, "Error creating db", slog.Any("err", err))
		os.Exit(1)
	}

	defer db.Close()

	err = db.RunMigrations(ctx, logger, migrations.MigrationsFS)
	if err != nil {
		logger.ErrorContext(ctx, "Error running migrations", slog.Any("err", err))
		os.Exit(1)
	}

	addr := os.Getenv("ADDR")
	if addr == "" {
		logger.Info("ADDR is not set, defaulting to :4000")
		addr = ":4000"
	}

	client := ironscripture.NewClaudeClient(logger)

	verseJob := jobs.NewGenerateVerseJob(db, logger, client)

	queReader, err := jobs.NewQueueReader(logger, verseJob)
	if err != nil {
		logger.ErrorContext(ctx, "Error creating queue reader", slog.Any("err", err))
		os.Exit(1)
	}

	eg, ctx := errgroup.WithContext(ctx)
	// go seedPastData(logger, db, client)

	// Initialize queue reader
	eg.Go(func() error {
		return queReader.Run(ctx)
	})

	a, err := srv.NewApp(logger, db, ui.TemplateFS)
	if err != nil {
		logger.ErrorContext(ctx, "Error creating app", slog.Any("err", err))
		os.Exit(1)
	}

	server := http.Server{
		Addr: addr,
		Handler: otelhttp.NewHandler(a.AppRoutes(), "ironscripture",
			otelhttp.WithMessageEvents(otelhttp.ReadEvents, otelhttp.WriteEvents),
			otelhttp.WithMeterProvider(telemetry.MeterProvider()),
			otelhttp.WithTracerProvider(telemetry.TracerProvider()),
		),
		ErrorLog:     slog.NewLogLogger(logger.Handler(), slog.LevelError),
		IdleTimeout:  time.Minute,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	eg.Go(func() error {
		logger.Info("starting server", slog.String("addr", addr))

		err := server.ListenAndServe()
		logger.Error(err.Error())
		return err
	})
	eg.Wait()
	os.Exit(0)
}

//
// const prompt = `
// Can you write me a verse from the Iron Scriptures a religious text about being a meathead at the gym? It should include the chapter and verse number as well as the verse text.
// Chose from one of the chapters below and use the theme that is listed with it, the chapters under the "Old Testament" header should be done in the style of the Old Testament of the
// Bible and the ones under the "New Testament" header should be done in the style of the New Testament of the Bible. The chapters are:
// """
// Old Testament
// - Genesis of Gains - The creation of the first gym and the founding principles of exercise
// - Exodumbbell - The journey from weakness to strength
// - Leviticus of Lifts - The proper form and technique laws
// - Numbers of Nutrition - Counting macros and nutritional guidelines
// - Deuteronomy of Discipline - Second telling of the commandments of consistency
// - The Book of Broshua - Conquering plateaus and claiming new PRs
// - Flexodus - The exodus from dad bod to six-pack
// - Reps - The cycle of resistance and growth
// - First Kings of the Kettlebell - The reign of the functional training monarchs
// - Second Kings of the Kettlebell - The continuation of functional strength rulers
// - Ironicles - The complete history of weightlifting
// - Psalms of the Pump - Poetic praise for the sacred feeling of muscle engagement
// - Proverbs of Protein - Wisdom about nutrition and recovery
// - Ecclesiastes of Endurance - Reflections on the long journey of fitness
// New Testament
// - The Gospel According to Swoluke - The teachings of the messiah of muscle
// - The Gospel According to Mass - The bulking philosophy
// - The Gospel According to Clark - The cutting philosophy
// - The Gospel According to Bro-hn - The balance of strength and aesthetics
// - Acts of the Spotters - Stories of those who support others on their journey
// - Quadrinthians - Letters to the leg day faithful
// - Delts - Guidance for shoulder development
// - Philippians of Fitness - Joy in the journey of physical development
// - Colossians of Cardio - Endurance training principles
// - Thighsalonians - Dedicated to leg development
// - Abdominations - The sacred scrolls of core strength
// - Treadmilus - Wisdom for the cardio faithful
// - Hebrews of HIIT - High Intensity Interval Training principles
// - Gains of James - Practical advice for real-world muscle building
// - Revelation of Recovery - The importance of rest and regeneration
// - Lamentations of Leg Day - Sacred suffering of the lower body faithful
// """
//
//   When returning the text return it in the following format:
// """
// # Chapter and Verse Numbers
// Verse Text
// """
// the recent chapters you chose were: %q so weight the others more heavily
// `
//
// func seedPastData(logger *slog.Logger, db store.DB, client ironscripture.ClaudeClient) {
// 	for day := 1; day <= 60; day++ {
// 		recentTitles, err := db.ListRecentTitles(context.Background(), 10)
// 		if err != nil {
// 			logger.ErrorContext(context.Background(), "Error listing recent titles", slog.Any("err", err))
// 			continue
// 		}
// 		body, err := client.GetClaudeResponse(context.Background(), fmt.Sprintf(prompt, strings.Join(recentTitles, ",")))
// 		if err != nil {
// 			logger.ErrorContext(context.Background(), "Error generating message", slog.Any("err", err))
// 			continue
// 		}
// 		dateString := time.Now().Add(time.Hour * time.Duration(-1*24*day)).Format("2006-01-02")
//
// 		title, verse := parseBody(body)
//
// 		err = db.CreateVerse(context.Background(), store.CreateVerseParams{
// 			Date:  dateString,
// 			Title: title,
// 			Verse: verse,
// 		})
// 		if err != nil {
// 			logger.ErrorContext(context.Background(), "Error creating verse", slog.Any("err", err))
// 			continue
// 		}
// 		logger.InfoContext(context.Background(), "Generated message", slog.String("date", dateString), slog.String("message", body))
// 	}
// }
//
// func parseBody(body string) (string, string) {
// 	lines := strings.Split(body, "\n")
// 	title, _ := strings.CutPrefix(lines[0], "# ")
// 	return title, strings.Join(lines[1:], "\n")
// }
