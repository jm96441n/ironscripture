package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/jm96441n/ironscripture/ironscripture"
	srv "github.com/jm96441n/ironscripture/ironscripture/http"
	"github.com/jm96441n/ironscripture/ironscripture/store"
	"github.com/jm96441n/ironscripture/metrics"
	"github.com/jm96441n/ironscripture/migrations"
	"github.com/jm96441n/ironscripture/ui"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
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

	cwd, err := os.Getwd()
	if err != nil {
		logger.ErrorContext(ctx, "Error getting current working directory", slog.Any("err", err))
		os.Exit(1)
	}

	err = os.MkdirAll(filepath.Join(cwd, "/data"), 0755)
	if err != nil {
		logger.ErrorContext(ctx, "Error creating data directory", slog.Any("err", err))
		os.Exit(1)
	}

	db, err := store.NewDB(ctx, logger, filepath.Join(cwd, "/data/ironscripture.db"))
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

	go seedPastData(logger, db, client)

	a, err := srv.NewApp(logger, db, client, ui.TemplateFS)
	if err != nil {
		logger.ErrorContext(ctx, "Error creating app", slog.Any("err", err))
		os.Exit(1)
	}

	go func() {
		server := http.Server{
			Addr: ":4004",
			Handler: otelhttp.NewHandler(a.InternalRoutes(), "ironscripture",
				otelhttp.WithMessageEvents(otelhttp.ReadEvents, otelhttp.WriteEvents),
				otelhttp.WithMeterProvider(telemetry.MeterProvider()),
				otelhttp.WithTracerProvider(telemetry.TracerProvider()),
			),
			ErrorLog:     slog.NewLogLogger(logger.Handler(), slog.LevelError),
			IdleTimeout:  time.Minute,
			ReadTimeout:  5 * time.Second,
			WriteTimeout: 10 * time.Second,
		}
		logger.Info("starting internal server", slog.String("addr", ":4004"))

		err = server.ListenAndServe()
		logger.Error(err.Error())
		os.Exit(1)
	}()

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

	logger.Info("starting server", slog.String("addr", addr))

	err = server.ListenAndServe()
	logger.Error(err.Error())
	os.Exit(1)
}

const prompt = "Can you write me a verse from the Iron Scriptures a religious text about being a meathead at the gym? It should include the chapter and verse number as well as the verse text."

func seedPastData(logger *slog.Logger, db store.DB, client ironscripture.ClaudeClient) {
	for day := range 60 {
		body, err := client.GetClaudeResponse(context.Background(), prompt)
		if err != nil {
			logger.ErrorContext(context.Background(), "Error generating message", slog.Any("err", err))
			continue
		}
		dateString := time.Now().Add(time.Hour * time.Duration(-1*24*day)).Format("2006-01-02")

		title, verse := parseBody(body)

		err = db.CreateVerse(context.Background(), store.CreateVerseParams{
			Date:  dateString,
			Title: title,
			Verse: verse,
		})
		if err != nil {
			logger.ErrorContext(context.Background(), "Error creating verse", slog.Any("err", err))
			continue
		}
		logger.InfoContext(context.Background(), "Generated message", slog.String("date", dateString), slog.String("message", body))
	}
}

func parseBody(body string) (string, string) {
	lines := strings.Split(body, "\n")
	title, _ := strings.CutPrefix(lines[0], "# ")
	return title, strings.Join(lines[1:], "\n")
}
