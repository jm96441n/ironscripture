package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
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
	_ "modernc.org/sqlite"
)

// Docker kills the container 10 seconds after it asks it to stop, and Kamal does
// not change that for apps behind its proxy. These run one after another, so
// their sum must stay below 10 seconds.
const (
	drainTimeout          = 5 * time.Second // requests and jobs
	dbCloseTimeout        = 1 * time.Second
	telemetryFlushTimeout = 2 * time.Second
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
	os.Exit(run())
}

// run starts the app and returns the exit status once it has shut down. It
// exists so that deferred cleanup happens before the process exits.
func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	// Stop catching signals after the first, so that a second one exits at once.
	context.AfterFunc(ctx, stop)

	level := logLevelFromString(os.Getenv("LOG_LEVEL"))
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	var version string

	buildInfo, ok := debug.ReadBuildInfo()
	if !ok {
		logger.ErrorContext(ctx, "Error reading build info")
		return 1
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
		return 1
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
		return 1
	}

	defer func() {
		// ctx may already be cancelled.
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), telemetryFlushTimeout)
		defer cancel()
		if err := telemetry.Shutdown(flushCtx); err != nil {
			logger.Error("Error shutting down telemetry", slog.Any("err", err))
		}
	}()

	logger = telemetry.Logger()
	logger.Info("successfully setup otel")

	err = os.MkdirAll("/appdata", 0755)
	if err != nil {
		logger.ErrorContext(ctx, "Error creating data directory", slog.Any("err", err))
		return 1
	}

	db, err := store.NewDB(ctx, logger, "/appdata/ironscripture.db")
	if err != nil {
		logger.ErrorContext(ctx, "Error creating db", slog.Any("err", err))
		return 1
	}

	defer closeDB(logger, db)

	err = db.RunMigrations(ctx, logger, migrations.MigrationsFS)
	if err != nil {
		logger.ErrorContext(ctx, "Error running migrations", slog.Any("err", err))
		return 1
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
		return 1
	}

	verseJob := jobs.NewGenerateVerseJob(db, logger, client, blueSkyClient)
	queue.RegisterJob(verseJob.Subject(), verseJob)

	a, err := srv.NewApp(logger, db, ui.TemplateFS)
	if err != nil {
		logger.ErrorContext(ctx, "Error creating app", slog.Any("err", err))
		return 1
	}

	server := &http.Server{
		Addr:         addr,
		Handler:      a.InstrumentedRoutes(telemetry.TracerProvider(), telemetry.MeterProvider()),
		ErrorLog:     slog.NewLogLogger(logger.Handler(), slog.LevelError),
		IdleTimeout:  time.Minute,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	if err := serve(ctx, logger, server, queReader, drainTimeout); err != nil {
		logger.ErrorContext(ctx, "Error serving", slog.Any("err", err))
		return 1
	}

	return 0
}

type queueReader interface {
	// RunReader runs jobs until ctx is done, then waits for running jobs to return.
	RunReader(ctx context.Context) error
}

// serve runs the server and the queue reader until ctx is done or the server
// fails. It then cancels running jobs, and waits up to timeout for them and for
// open requests to finish.
func serve(ctx context.Context, logger *slog.Logger, server *http.Server, reader queueReader, timeout time.Duration) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		// The site can still show existing verses without the queue.
		if err := reader.RunReader(ctx); err != nil {
			logger.ErrorContext(ctx, "queue reader failed, no verses will be generated", slog.Any("err", err))
		}
	}()

	serverErr := make(chan error, 1)
	go func() {
		logger.InfoContext(ctx, "starting server", slog.String("addr", server.Addr))
		serverErr <- server.ListenAndServe()
	}()

	var errs []error
	select {
	case <-ctx.Done():
		logger.InfoContext(ctx, "shutting down")
	case err := <-serverErr:
		errs = append(errs, fmt.Errorf("server stopped: %w", err))
		cancel()
	}

	drainCtx, cancelDrain := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancelDrain()

	if err := server.Shutdown(drainCtx); err != nil {
		errs = append(errs, fmt.Errorf("waiting for open requests: %w", err))
		server.Close()
	}

	select {
	case <-readerDone:
	case <-drainCtx.Done():
		// If the requests used up the timeout, both channels may be ready.
		select {
		case <-readerDone:
		default:
			errs = append(errs, fmt.Errorf("waiting for running jobs: %w", drainCtx.Err()))
		}
	}

	return errors.Join(errs...)
}

// closeDB closes the database, but gives up waiting after dbCloseTimeout because
// Close takes no context and may block on disk writes.
func closeDB(logger *slog.Logger, db store.DB) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		db.Close() // logs its own error
	}()

	select {
	case <-done:
	case <-time.After(dbCloseTimeout):
		logger.Error("timed out closing db")
	}
}

// getEnvOrDefault returns the environment variable value or a default if not set
func getEnvOrDefault(key, defaultValue string) string {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	return value
}
