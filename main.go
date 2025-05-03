package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/jm96441n/ironscripture/ironscripture"
	srv "github.com/jm96441n/ironscripture/ironscripture/http"
	"github.com/jm96441n/ironscripture/ironscripture/jobs"
	"github.com/jm96441n/ironscripture/ironscripture/queue"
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

	queReader, err := queue.New(logger)
	if err != nil {
		logger.ErrorContext(ctx, "Error creating queue reader", slog.Any("err", err))
		os.Exit(1)
	}

	verseJob := jobs.NewGenerateVerseJob(db, logger, client)
	queue.RegisterJob(verseJob.Subject(), verseJob)

	eg, ctx := errgroup.WithContext(ctx)

	eg.Go(func() error {
		seedPastData(logger, db, client)
		return nil
	})

	// Initialize queue reader
	eg.Go(func() error {
		return queReader.RunReader(ctx)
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

func seedPastData(logger *slog.Logger, db store.DB, client ironscripture.ClaudeClient) {
	prompt := string(jobs.PromptBytes)

	endDate, err := time.Parse("2006-01-02", "2025-03-25")
	if err != nil {
		panic("oh no")
	}
	curDate, err := time.Parse("2006-01-02", "2025-05-02")
	if err != nil {
		panic("oh no")
	}
	for curDate.After(endDate) {
		recentTitles, err := db.ListRecentTitles(context.Background(), 10)
		if err != nil {
			logger.ErrorContext(context.Background(), "Error listing recent titles", slog.Any("err", err))
			continue
		}
		// titlesPrimpt := fmt.Sprintf(prompt, strings.Join(recentTitles, ","))
		// fmt.Println(titlesPrimpt)
		body, err := client.GetClaudeResponse(context.Background(), fmt.Sprintf(prompt, strings.Join(recentTitles, ",")))
		if err != nil {
			logger.ErrorContext(context.Background(), "Error generating message", slog.Any("err", err))
			continue
		}
		dateString := curDate.Format("2006-01-02")

		title, verse := parseBody(body)

		err = db.UpdateVerse(context.Background(), store.CreateVerseParams{
			Date:       dateString,
			Title:      title,
			Verse:      verse,
			SourceData: body,
		})
		if err != nil {
			logger.ErrorContext(context.Background(), "Error creating verse", slog.Any("err", err))
			continue
		}
		logger.InfoContext(context.Background(), "Generated message", slog.String("date", dateString), slog.String("message", body))
		curDate = curDate.Add(-24 * time.Hour)
	}
}

func parseBody(body string) (string, string) {
	lines := strings.Split(body, "\n")
	title, _ := strings.CutPrefix(lines[0], "# ")
	return title, strings.Join(lines[1:], "\n")
}
