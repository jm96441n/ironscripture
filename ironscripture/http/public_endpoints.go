package http

import (
	"encoding/json"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jm96441n/ironscripture/ui"
)

func (a App) AppRoutes() http.Handler {
	router := http.NewServeMux()

	fsys, err := fs.Sub(ui.TemplateFS, "dist")
	if err != nil {
		log.Fatal(err)
	}

	// Create a file server handler
	fileServer := http.FileServer(http.FS(fsys))
	router.Handle("GET /dist/", http.StripPrefix("/dist", fileServer))
	routes := []route{
		{
			path:    "GET /",
			handler: a.homeHandler,
		},
		{
			path:    "GET /health",
			handler: a.healthHandler,
		},
	}

	applyRoutes(router, routes)

	return router
}

func (a App) homeHandler(w http.ResponseWriter, r *http.Request) {
	logger := a.logger.With("handler", "verseHandler")
	pageData := PageData{
		PrevEntries: make([]PageVerse, 0),
	}

	curEntryWasSet := false
	err := a.db.ListVerses(r.Context(), func(date, title, verse string) {
		v := PageVerse{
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
	})
	if err != nil {
		logger.ErrorContext(r.Context(), "Error listing verses", slog.Any("err", err))
		a.serverError(w, r, err)
		return
	}

	a.render(w, r, http.StatusOK, "home.gohtml", pageData)
}

func buildPageVerse(content, date string) PageVerse {
	lines := strings.Split(content, "\n")
	title, _ := strings.CutPrefix(lines[0], "# ")
	verse := PageVerse{
		Date:  date,
		Title: title,
		Verse: lines[1:],
	}

	return verse
}

type PageData struct {
	CurEntry    PageVerse
	PrevEntries []PageVerse
}

type PageVerse struct {
	Date  string
	Title string
	Verse []string
}

// healthHandler responds with a 200 OK status to indicate the service is up and running
func (a App) healthHandler(w http.ResponseWriter, r *http.Request) {
	type HealthResponse struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}

	response := HealthResponse{
		Status:  "ok",
		Version: "1.0.0",
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(response)
}
