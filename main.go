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
	"github.com/jm96441n/ironscripture/ironscripture/queue"
	"github.com/jm96441n/ironscripture/ironscripture/socials"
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

	// Initialize BlueSky client
	blueSkyClient := socials.NewBlueSkyClient(logger, socials.BlueSkyConfig{
		APIHost:  getEnvOrDefault("BLUESKY_API_HOST", socials.DefaultAPIHost),
		Handle:   os.Getenv("BLUESKY_HANDLE"),
		Password: os.Getenv("BLUESKY_PASSWORD"),
		Enabled:  os.Getenv("BLUESKY_ENABLED") == "true",
	},
	)

	queReader, err := queue.New(logger)
	if err != nil {
		logger.ErrorContext(ctx, "Error creating queue reader", slog.Any("err", err))
		os.Exit(1)
	}

	verseJob := jobs.NewGenerateVerseJob(db, logger, client, blueSkyClient)
	queue.RegisterJob(verseJob.Subject(), verseJob)

	eg, ctx := errgroup.WithContext(ctx)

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

// getEnvOrDefault returns the environment variable value or a default if not set
func getEnvOrDefault(key, defaultValue string) string {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	return value
}
