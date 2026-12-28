package http

import (
	"bytes"
	"context"
	"embed"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/jm96441n/assetid/assetid"
	"github.com/jm96441n/ironscripture/ironscripture/store"
	"github.com/jm96441n/ironscripture/metrics"
)

type verseStore interface {
	CreateVerse(ctx context.Context, verse store.CreateVerseParams) (bool, error)
	ListVerses(ctx context.Context, assignFn func(date, title, verse string), order store.ListOrdering) error
	GetVerse(ctx context.Context, dateString string, assignFn func(date, title, verse string)) error
	VerseExists(ctx context.Context, dateString string) (bool, error)
}

type App struct {
	logger        *slog.Logger
	templateCache map[string]*template.Template
	db            verseStore
	loader        *assetid.Loader
	commit        string
}

// NewApp returns an App that reports commit, the SHA it was built from, in /health.
func NewApp(logger *slog.Logger, db verseStore, uiFS embed.FS, commit string) (App, error) {
	assetDir, err := fs.Sub(uiFS, "dist")
	if err != nil {
		logger.Error(err.Error())
		return App{}, err
	}

	loader, err := assetid.NewLoader(assetDir, "manifest.json")
	if err != nil {
		logger.Error("error loading manifest", slog.Any("err", err.Error()))
		return App{}, err
	}
	app := App{
		logger: logger,
		db:     db,
		loader: loader,
		commit: commit,
	}

	if err := app.initTemplateCache(uiFS); err != nil {
		return App{}, err
	}

	return app, nil
}

type route struct {
	path    string
	handler http.Handler
}

func (a *App) render(w http.ResponseWriter, r *http.Request, status int, page string, data interface{}) {
	ts, ok := a.templateCache[page]

	if !ok {
		// programmer error
		panic("template does not exist for page")
	}

	buf := bytes.NewBuffer([]byte{})

	// write to the buffer  to check if we have any template errors before rendering the response
	err := ts.ExecuteTemplate(buf, "base", data)
	if err != nil {
		a.serverError(w, r, err)
		return
	}

	w.WriteHeader(status)

	buf.WriteTo(w)
}

func (a *App) notFound(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, http.StatusNotFound, "404.gohtml", nil)
}

func (a *App) serverError(w http.ResponseWriter, r *http.Request, err error) {
	method := r.Method
	uri := r.URL.RequestURI()

	ctx, span, _ := metrics.SpanFromContext(r.Context(), "serverError")
	defer span.End()

	a.logger.ErrorContext(ctx, err.Error(), slog.String("method", method), slog.String("uri", uri))

	a.render(w, r, http.StatusInternalServerError, "500.gohtml", nil)
}

func applyRoutes(s *http.ServeMux, routes []route) {
	for _, r := range routes {
		s.Handle(r.path, r.handler)
	}
}
