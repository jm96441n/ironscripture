package http

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jm96441n/ironscripture/ironscripture/store"
	"github.com/jm96441n/ironscripture/ui"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// InstrumentedRoutes returns AppRoutes wrapped in the server's tracing and metrics.
// This is the only place requests are instrumented; wrapping individual routes as
// well would record every request twice.
func (a App) InstrumentedRoutes(tp trace.TracerProvider, mp metric.MeterProvider) http.Handler {
	// RouteMiddleware puts http.route on the span; without it only metrics get it.
	return otelhttp.NewHandler(otelhttp.RouteMiddleware(a.AppRoutes()), "ironscripture",
		otelhttp.WithMessageEvents(otelhttp.ReadEvents, otelhttp.WriteEvents),
		otelhttp.WithTracerProvider(tp),
		otelhttp.WithMeterProvider(mp),
		otelhttp.WithRouteTracking(),
	)
}

func (a App) AppRoutes() http.Handler {
	router := http.NewServeMux()

	fsys, err := fs.Sub(ui.TemplateFS, "dist")
	if err != nil {
		log.Fatal(err)
	}

	// Create a file server handler
	fileServer := http.FileServer(http.FS(fsys))
	routes := []route{
		{
			path:    "GET /dist/",
			handler: http.StripPrefix("/dist", fileServer),
		},
		{
			path:    "GET /health",
			handler: http.HandlerFunc(a.healthHandler),
		},
		{
			path:    "GET /verse/{date}",
			handler: http.HandlerFunc(a.showVerseHandler),
		},
		{
			path:    "GET /",
			handler: http.HandlerFunc(a.homeHandler),
		},
	}

	applyRoutes(router, routes)

	return router
}

func (a App) homeHandler(w http.ResponseWriter, r *http.Request) {
	logger := a.logger.With("handler", "homeHandler")
	if r.URL.Path != "/" {
		a.notFound(w, r)
		return
	}

	pageData := HomePageData{
		PrevEntries: make([]PageVerseData, 0),
	}

	curEntryWasSet := false
	err := a.db.ListVerses(r.Context(), func(date, title, verse string) {
		v := PageVerseData{
			Date:  date,
			Title: title,
			Verse: strings.Split(verse, "\n"),
		}

		if !curEntryWasSet {
			pageData.CurEntry = v
			curEntryWasSet = true
			return
		}

		pageData.PrevEntries = append(pageData.PrevEntries, v)
	}, store.Desc)
	if err != nil {
		logger.ErrorContext(r.Context(), "Error listing verses", slog.Any("err", err))
		a.serverError(w, r, err)
		return
	}

	logger.InfoContext(r.Context(), "serving home page")

	a.render(w, r, http.StatusOK, "home.gohtml", pageData)
}

func buildPageVerse(content, date string) PageVerseData {
	lines := strings.Split(content, "\n")
	title, _ := strings.CutPrefix(lines[0], "# ")
	verse := PageVerseData{
		Date:  date,
		Title: title,
		Verse: lines[1:],
	}

	return verse
}

func (a App) showVerseHandler(w http.ResponseWriter, r *http.Request) {
	logger := a.logger.With("handler", "showVerseHandler")
	var pd PageVerseData

	dateString := r.PathValue("date")

	err := a.db.GetVerse(r.Context(), dateString, func(date, title, verse string) {
		pd = PageVerseData{
			Date:  date,
			Title: title,
			Verse: strings.Split(verse, "\n"),
		}
	})

	if errors.Is(err, store.ErrNoRows) {
		logger.ErrorContext(r.Context(), "Record does not exist for date", slog.Any("err", err), slog.Any("date", dateString))
		a.notFound(w, r)
		return
	}

	if err != nil {
		logger.ErrorContext(r.Context(), "Error getting verse", slog.Any("err", err))
		a.serverError(w, r, err)
		return
	}

	pd.PrevExists, err = a.db.VerseExists(r.Context(), prevDate(a.logger)(pd.Date))
	if err != nil {
		logger.ErrorContext(r.Context(), "Error checking if prev verse exists", slog.Any("err", err))
		a.serverError(w, r, err)
		return
	}

	pd.NextExists, err = a.db.VerseExists(r.Context(), nextDate(a.logger)(pd.Date))
	if err != nil {
		logger.ErrorContext(r.Context(), "Error checking if next verse exists", slog.Any("err", err))
		a.serverError(w, r, err)
		return
	}

	a.render(w, r, http.StatusOK, "verse.gohtml", pd)
}

// healthHandler responds with a 200 OK status to indicate the service is up and
// running, and says which commit it was built from.
func (a App) healthHandler(w http.ResponseWriter, r *http.Request) {
	type HealthResponse struct {
		Status  string `json:"status"`
		Version string `json:"version"`
		Commit  string `json:"commit"` // empty if the build had no VCS info
	}

	response := HealthResponse{
		Status:  "ok",
		Version: "1.0.0",
		Commit:  a.commit,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(response)
}
