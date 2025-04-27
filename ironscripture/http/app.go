package http

import (
	"bytes"
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"text/template"

	"github.com/jm96441n/assetid/assetid"
	"github.com/jm96441n/ironscripture/ironscripture/store"
	"github.com/jm96441n/ironscripture/metrics"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

type claude interface {
	GetClaudeResponse(ctx context.Context, prompt string) (string, error)
}

type verseStore interface {
	CreateVerse(ctx context.Context, verse store.CreateVerseParams) error
	ListVerses(ctx context.Context, assignFn func(date, title, verse string)) error
}

type App struct {
	logger        *slog.Logger
	templateCache map[string]*template.Template
	db            verseStore
	claudeClient  claude
	loader        *assetid.Loader
}

func NewApp(logger *slog.Logger, db verseStore, claudeClient claude, uiFS embed.FS) (App, error) {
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
		logger:       logger,
		db:           db,
		claudeClient: claudeClient,
		loader:       loader,
	}

	if err := app.initTemplateCache(uiFS); err != nil {
		return App{}, err
	}

	return app, nil
}

type route struct {
	path    string
	handler http.HandlerFunc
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

func (a *App) serverError(w http.ResponseWriter, r *http.Request, err error) {
	method := r.Method
	uri := r.URL.RequestURI()

	ctx, span, _ := metrics.SpanFromContext(r.Context(), "serverError")
	defer span.End()

	a.logger.ErrorContext(ctx, err.Error(), slog.String("method", method), slog.String("uri", uri))
	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}

func applyRoutes(s *http.ServeMux, routes []route) {
	for _, r := range routes {
		handlerFunc := otelhttp.NewHandler(otelhttp.WithRouteTag(r.path, r.handler), r.path).(http.HandlerFunc)

		s.Handle(r.path, handlerFunc)
	}
}

func (a *App) assetPath(path string) string {
	return a.loader.Path(path)
}

func (a *App) templFunctions() template.FuncMap {
	return template.FuncMap{
		"assetPath": a.assetPath,
	}
}

func (a *App) initTemplateCache(filesystem embed.FS) error {
	cache := make(map[string]*template.Template)

	fs.WalkDir(filesystem, "html", func(path string, d fs.DirEntry, _ error) error {
		if d.IsDir() {
			return nil
		}

		name, _ := strings.CutPrefix(path, "html/pages/")

		var patterns []string

		patterns = []string{
			"html/base.gohtml",
		}

		patterns = append(patterns, path)

		// parse the base template file into a template set
		ts, err := template.New(name).Funcs(a.templFunctions()).ParseFS(filesystem, patterns...)
		if err != nil {
			return err
		}

		cache[name] = ts
		return nil
	})

	a.templateCache = cache
	return nil
}
