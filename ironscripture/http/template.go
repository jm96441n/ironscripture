package http

import (
	"embed"
	"html/template"
	"io/fs"
	"log/slog"
	"strings"
	"time"
)

type HomePageData struct {
	CurEntry    PageVerseData
	PrevEntries []PageVerseData
}

type PageVerseData struct {
	Date       string
	Title      string
	Verse      []string
	PrevExists bool
	NextExists bool
}

type CurrentVersePageData struct {
	Header     string
	Date       string
	Title      string
	Verse      []string
	PrevExists bool
	NextExists bool
}

func (a *App) initTemplateCache(filesystem embed.FS) error {
	cache := make(map[string]*template.Template)

	fs.WalkDir(filesystem, "html", func(path string, d fs.DirEntry, _ error) error {
		if d.IsDir() {
			return nil
		}

		name, _ := strings.CutPrefix(path, "html/pages/")

		if strings.Contains(name, "partials") || name == "base.gohtml" {
			return nil
		}

		var patterns []string

		patterns = []string{
			"html/base.gohtml",
			"html/pages/partials/*.gohtml",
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

func (a *App) assetPath(path string) string {
	return a.loader.Path(path)
}

func (a *App) templFunctions() template.FuncMap {
	return template.FuncMap{
		"assetPath": a.assetPath,
		"prevDate":  prevDate(a.logger),
		"nextDate":  nextDate(a.logger),
		"navDate": func(date string) string {
			// takes a date in the form of YYYY-MM-DD and returns a date in the form of Month Day
			t, _ := time.Parse("2006-01-02", date)
			return t.Format("Jan 2")
		},
		"mainVerse": func(pd PageVerseData, header string) CurrentVersePageData {
			return CurrentVersePageData{
				Header:     header,
				Date:       pd.Date,
				Title:      pd.Title,
				Verse:      pd.Verse,
				PrevExists: pd.PrevExists,
				NextExists: pd.NextExists,
			}
		},
	}
}

func prevDate(logger *slog.Logger) func(date string) string {
	return func(date string) string {
		// take in a date string of format YYYY-MM-DD and return a date string of format YYYY-MM-DD of the previous day
		t, err := time.Parse("2006-01-02", date)
		if err != nil {
			logger.Error("error parsing date", slog.Any("err", err))
			return ""
		}
		t = t.AddDate(0, 0, -1)
		return t.Format("2006-01-02")
	}
}

func nextDate(logger *slog.Logger) func(date string) string {
	return func(date string) string {
		// take in a date string of format YYYY-MM-DD and return a date string of format YYYY-MM-DD of the next day
		t, err := time.Parse("2006-01-02", date)
		if err != nil {
			logger.Error("error parsing date", slog.Any("err", err))
			return ""
		}
		t = t.AddDate(0, 0, 1)
		return t.Format("2006-01-02")
	}
}
