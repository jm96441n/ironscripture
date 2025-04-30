package http

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template"

	"github.com/jm96441n/assetid/assetid"
	"github.com/jm96441n/ironscripture/ironscripture/store"
)

func TestShowVerseHandler(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	t.Run("renders specific verse when found", func(t *testing.T) {
		// Load the real templates
		tmpl, err := loadVerseTemplate(logger)
		if err != nil {
			t.Fatalf("Failed to load real templates: %v", err)
		}

		// Create a loader for asset paths
		loader := &assetid.Loader{}

		// Create mock DB with verse data
		db := mockDB{
			getVerseFn: func(ctx context.Context, dateString string, fn func(date, title, verse string)) error {
				if dateString == "2025-04-26" {
					fn("2025-04-26", "Flexodus 3:16", "Thou shalt not skip leg day")
					return nil
				}
				return fs.ErrNotExist
			},
			verseExistsFn: func(ctx context.Context, dateString string) (bool, error) {
				// Simulate verse exists for 2025-04-25 and 2025-04-27
				return dateString == "2025-04-25" || dateString == "2025-04-27", nil
			},
		}

		app := App{
			logger: logger,
			db:     db,
			loader: loader,
			templateCache: map[string]*template.Template{
				"verse.gohtml": tmpl,
			},
		}

		// Create request with URL parameter
		r := httptest.NewRequest("GET", "/verse/2025-04-26", nil)
		r.SetPathValue("date", "2025-04-26")
		w := httptest.NewRecorder()

		app.showVerseHandler(w, r)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}

		// Check for expected content in the response
		body := w.Body.String()
		if !strings.Contains(body, "Flexodus 3:16") {
			t.Errorf("Expected body to contain 'Flexodus 3:16', got %q", body)
		}

		if !strings.Contains(body, "Thou shalt not skip leg day") {
			t.Errorf("Expected body to contain verse content, got %q", body)
		}

		// Check for navigation links
		if !strings.Contains(body, "Previous") {
			t.Errorf("Expected body to contain 'Previous' link, got %q", body)
		}

		if !strings.Contains(body, "Next") {
			t.Errorf("Expected body to contain 'Next' link, got %q", body)
		}
	})

	t.Run("renders verse with only next link", func(t *testing.T) {
		// Load the real templates
		tmpl, err := loadVerseTemplate(logger)
		if err != nil {
			t.Fatalf("Failed to load real templates: %v", err)
		}

		db := mockDB{
			getVerseFn: func(ctx context.Context, dateString string, fn func(date, title, verse string)) error {
				if dateString == "2025-04-26" {
					fn("2025-04-26", "Flexodus 3:16", "Thou shalt not skip leg day")
					return nil
				}
				return fs.ErrNotExist
			},
			verseExistsFn: func(ctx context.Context, dateString string) (bool, error) {
				// Only next date exists
				return dateString == "2025-04-27", nil
			},
		}

		app := App{
			logger: logger,
			db:     db,
			templateCache: map[string]*template.Template{
				"verse.gohtml": tmpl,
			},
		}

		r := httptest.NewRequest("GET", "/verse/2025-04-26", nil)
		r.SetPathValue("date", "2025-04-26")
		w := httptest.NewRecorder()

		app.showVerseHandler(w, r)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}

		body := w.Body.String()
		if strings.Contains(body, "Previous") {
			t.Errorf("Expected body to NOT contain 'Previous' link, got %q", body)
		}

		if !strings.Contains(body, "Next") {
			t.Errorf("Expected body to contain 'Next' link, got %q", body)
		}
	})

	t.Run("renders verse with only previous link", func(t *testing.T) {
		// Load the real templates
		tmpl, err := loadVerseTemplate(logger)
		if err != nil {
			t.Fatalf("Failed to load real templates: %v", err)
		}

		db := mockDB{
			getVerseFn: func(ctx context.Context, dateString string, fn func(date, title, verse string)) error {
				if dateString == "2025-04-26" {
					fn("2025-04-26", "Flexodus 3:16", "Thou shalt not skip leg day")
					return nil
				}
				return fs.ErrNotExist
			},
			verseExistsFn: func(ctx context.Context, dateString string) (bool, error) {
				// Only previous date exists
				return dateString == "2025-04-25", nil
			},
		}

		app := App{
			logger: logger,
			db:     db,
			templateCache: map[string]*template.Template{
				"verse.gohtml": tmpl,
			},
		}

		r := httptest.NewRequest("GET", "/verse/2025-04-26", nil)
		r.SetPathValue("date", "2025-04-26")
		w := httptest.NewRecorder()

		app.showVerseHandler(w, r)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}

		body := w.Body.String()
		if !strings.Contains(body, "Previous") {
			t.Errorf("Expected body to contain 'Previous' link, got %q", body)
		}

		if strings.Contains(body, "Next") {
			t.Errorf("Expected body to NOT contain 'Next' link, got %q", body)
		}
	})

	t.Run("renders 404 page when verse not found", func(t *testing.T) {
		// Load the real templates
		tmpl404, err := load404Template()
		if err != nil {
			t.Fatalf("Failed to load 404 template: %v", err)
		}

		db := mockDB{
			getVerseFn: func(ctx context.Context, dateString string, fn func(date, title, verse string)) error {
				// Return the ErrNoRows error to simulate verse not found
				return store.ErrNoRows
			},
		}

		app := App{
			logger: logger,
			db:     db,
			templateCache: map[string]*template.Template{
				"404.gohtml": tmpl404,
			},
		}

		r := httptest.NewRequest("GET", "/verse/2099-12-31", nil)
		r.SetPathValue("date", "2099-12-31")
		w := httptest.NewRecorder()

		app.showVerseHandler(w, r)

		if w.Code != http.StatusNotFound {
			t.Errorf("Expected status code %d, got %d", http.StatusNotFound, w.Code)
		}

		// Check for expected content in the 404 page
		body := w.Body.String()
		if !strings.Contains(body, "404") {
			t.Errorf("Expected body to contain '404', got %q", body)
		}

		if !strings.Contains(body, "Page Not Found") {
			t.Errorf("Expected body to contain 'Page Not Found', got %q", body)
		}

		if !strings.Contains(body, "Return to Today's Verse") {
			t.Errorf("Expected body to contain 'Return to Today's Verse', got %q", body)
		}
	})

	t.Run("handles other database errors with 500 status", func(t *testing.T) {
		db := mockDB{
			getVerseFn: func(ctx context.Context, dateString string, fn func(date, title, verse string)) error {
				return errors.New("database connection error")
			},
		}

		app := App{
			logger: logger,
			db:     db,
		}

		r := httptest.NewRequest("GET", "/verse/2025-04-26", nil)
		r.SetPathValue("date", "2025-04-26")
		w := httptest.NewRecorder()

		app.showVerseHandler(w, r)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("Expected status code %d, got %d", http.StatusInternalServerError, w.Code)
		}
	})

	t.Run("handles PrevExists error", func(t *testing.T) {
		db := mockDB{
			getVerseFn: func(ctx context.Context, dateString string, fn func(date, title, verse string)) error {
				fn("2025-04-26", "Flexodus 3:16", "Thou shalt not skip leg day")
				return nil
			},
			verseExistsFn: func(ctx context.Context, dateString string) (bool, error) {
				if dateString == prevDate(logger)("2025-04-26") {
					return false, errors.New("database error checking previous verse")
				}
				return true, nil
			},
		}

		app := App{
			logger: logger,
			db:     db,
		}

		r := httptest.NewRequest("GET", "/verse/2025-04-26", nil)
		r.SetPathValue("date", "2025-04-26")
		w := httptest.NewRecorder()

		app.showVerseHandler(w, r)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("Expected status code %d, got %d", http.StatusInternalServerError, w.Code)
		}
	})

	t.Run("handles NextExists error", func(t *testing.T) {
		db := mockDB{
			getVerseFn: func(ctx context.Context, dateString string, fn func(date, title, verse string)) error {
				fn("2025-04-26", "Flexodus 3:16", "Thou shalt not skip leg day")
				return nil
			},
			verseExistsFn: func(ctx context.Context, dateString string) (bool, error) {
				if dateString == prevDate(logger)("2025-04-26") {
					return true, nil
				}
				return false, errors.New("database error checking next verse")
			},
		}

		app := App{
			logger: logger,
			db:     db,
		}

		r := httptest.NewRequest("GET", "/verse/2025-04-26", nil)
		r.SetPathValue("date", "2025-04-26")
		w := httptest.NewRecorder()

		app.showVerseHandler(w, r)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("Expected status code %d, got %d", http.StatusInternalServerError, w.Code)
		}
	})
}

// loadVerseTemplate loads the actual UI templates from the filesystem for testing
func loadVerseTemplate(logger *slog.Logger) (*template.Template, error) {
	// Find the project root directory
	projectRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		return nil, err
	}

	// Paths to template files
	baseTemplatePath := filepath.Join(projectRoot, "ui", "html", "base.gohtml")
	verseTemplatePath := filepath.Join(projectRoot, "ui", "html", "pages", "verse.gohtml")

	// Create new template with FuncMap
	tmpl := template.New("base").Funcs(template.FuncMap{
		"assetPath": func(path string) string { return "/dist/" + path },
		"prevDate":  prevDate(logger),
		"nextDate":  nextDate(logger),
		"navDate":   func(date string) string { return date }, // Simplified for testing
	})

	// Parse the base template
	tmpl, err = tmpl.ParseFiles(baseTemplatePath)
	if err != nil {
		return nil, err
	}

	// Parse the verse template
	tmpl, err = tmpl.ParseFiles(verseTemplatePath)
	if err != nil {
		return nil, err
	}

	return tmpl, nil
}

// load404Template loads the 404 template for testing
func load404Template() (*template.Template, error) {
	// Find the project root directory
	projectRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		return nil, err
	}

	// Paths to template files
	baseTemplatePath := filepath.Join(projectRoot, "ui", "html", "base.gohtml")
	notFoundTemplatePath := filepath.Join(projectRoot, "ui", "html", "pages", "404.gohtml")

	// Create new template with FuncMap
	tmpl := template.New("base").Funcs(template.FuncMap{
		"assetPath": func(path string) string { return "/dist/" + path },
	})

	// Parse the base template
	tmpl, err = tmpl.ParseFiles(baseTemplatePath)
	if err != nil {
		return nil, err
	}

	// Parse the 404 template
	tmpl, err = tmpl.ParseFiles(notFoundTemplatePath)
	if err != nil {
		return nil, err
	}

	return tmpl, nil
}
