package http

import (
	"context"
	"encoding/json"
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

// Mock DB implementation for testing
type mockDB struct {
	listVersesFn  func(ctx context.Context, fn func(date, title, verse string)) error
	getVerseFn    func(ctx context.Context, dateString string, fn func(date, title, verse string)) error
	createVerseFn func(ctx context.Context, params store.CreateVerseParams) error
	verseExistsFn func(ctx context.Context, dateString string) (bool, error)
	closeFn       func() error
}

func (m mockDB) ListVerses(ctx context.Context, fn func(date, title, verse string)) error {
	return m.listVersesFn(ctx, fn)
}

func (m mockDB) GetVerse(ctx context.Context, dateString string, fn func(date, title, verse string)) error {
	if m.getVerseFn != nil {
		return m.getVerseFn(ctx, dateString, fn)
	}
	return nil
}

func (m mockDB) CreateVerse(ctx context.Context, params store.CreateVerseParams) error {
	if m.createVerseFn != nil {
		return m.createVerseFn(ctx, params)
	}
	return nil
}

func (m mockDB) VerseExists(ctx context.Context, dateString string) (bool, error) {
	if m.verseExistsFn != nil {
		return m.verseExistsFn(ctx, dateString)
	}
	return false, nil
}

func (m mockDB) Close() error {
	if m.closeFn != nil {
		return m.closeFn()
	}
	return nil
}

// Mock claude implementation for testing
// type mockClaude struct{}

// func (m mockClaude) GetClaudeResponse(ctx context.Context, prompt string) (string, error) {
// return "", nil
// }

func TestAppRoutes(t *testing.T) {
	t.Run("AppRoutes returns HTTP handler", func(t *testing.T) {
		logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
		db := mockDB{
			listVersesFn: func(ctx context.Context, fn func(date, title, verse string)) error {
				return nil
			},
		}

		app := App{
			logger: logger,
			db:     db,
		}

		handler := app.AppRoutes()
		if handler == nil {
			t.Error("Expected non-nil handler, got nil")
		}
	})
}

func TestHomeHandler(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	t.Run("renders current and previous entries with real templates", func(t *testing.T) {
		// Load the real templates from the file system
		tmpl, err := loadRealTemplates()
		if err != nil {
			t.Fatalf("Failed to load real templates: %v", err)
		}

		// Create a loader for asset paths
		loader := &assetid.Loader{}

		db := mockDB{
			listVersesFn: func(ctx context.Context, fn func(date, title, verse string)) error {
				// Simulate 3 verses in DB - first becomes current, others become previous
				fn("2025-04-26", "Flexodus 3:16", "Thou shalt not skip leg day")
				fn("2025-04-27", "Gainesis 2:5", "On the fifth day, protein was created")
				fn("2025-04-28", "Bicepticus 7:12", "Blessed are the spotters")
				return nil
			},
		}

		app := App{
			logger: logger,
			db:     db,
			loader: loader,
			templateCache: map[string]*template.Template{
				"home.gohtml": tmpl,
			},
		}

		r := httptest.NewRequest("GET", "/", nil)
		w := httptest.NewRecorder()

		app.homeHandler(w, r)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}

		// Check for expected content in the response
		body := w.Body.String()
		if !strings.Contains(body, "Flexodus 3:16") {
			t.Errorf("Expected body to contain 'Flexodus 3:16', got %q", body)
		}

		if !strings.Contains(body, "Today's Wisdom") {
			t.Errorf("Expected body to contain 'Today's Wisdom', got %q", body)
		}

		if !strings.Contains(body, "Gainesis 2:5") {
			t.Errorf("Expected body to contain 'Gainesis 2:5', got %q", body)
		}

		if !strings.Contains(body, "Bicepticus 7:12") {
			t.Errorf("Expected body to contain 'Bicepticus 7:12', got %q", body)
		}
	})

	t.Run("handles empty verses with real templates", func(t *testing.T) {
		// Load the real templates from the file system
		tmpl, err := loadRealTemplates()
		if err != nil {
			t.Fatalf("Failed to load real templates: %v", err)
		}

		db := mockDB{
			listVersesFn: func(ctx context.Context, fn func(date, title, verse string)) error {
				// No verses
				return nil
			},
		}

		app := App{
			logger: logger,
			db:     db,
			templateCache: map[string]*template.Template{
				"home.gohtml": tmpl,
			},
		}

		r := httptest.NewRequest("GET", "/", nil)
		w := httptest.NewRecorder()

		app.homeHandler(w, r)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}

		// With no verses, page should render with empty data
		body := w.Body.String()
		if !strings.Contains(body, "Today's Wisdom •") && !strings.Contains(body, "Previous Verses") {
			t.Errorf("Expected template to render even with empty data, got %q", body)
		}
	})

	t.Run("handles database error", func(t *testing.T) {
		db := mockDB{
			listVersesFn: func(ctx context.Context, fn func(date, title, verse string)) error {
				return fs.ErrNotExist
			},
		}

		app := App{
			logger: logger,
			db:     db,
		}

		r := httptest.NewRequest("GET", "/", nil)
		w := httptest.NewRecorder()

		app.homeHandler(w, r)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("Expected status code %d, got %d", http.StatusInternalServerError, w.Code)
		}
	})
}

func TestHealthHandler(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	t.Run("returns 200 OK with JSON health status", func(t *testing.T) {
		db := mockDB{
			listVersesFn: func(ctx context.Context, fn func(date, title, verse string)) error {
				return nil
			},
		}

		app := App{
			logger: logger,
			db:     db,
		}

		r := httptest.NewRequest("GET", "/health", nil)
		w := httptest.NewRecorder()

		app.healthHandler(w, r)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}

		contentType := w.Header().Get("Content-Type")
		if contentType != "application/json" {
			t.Errorf("Expected Content-Type %q, got %q", "application/json", contentType)
		}

		// Parse the response JSON
		var response struct {
			Status  string `json:"status"`
			Version string `json:"version"`
		}

		if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
			t.Fatalf("Failed to decode JSON response: %v", err)
		}

		if response.Status != "ok" {
			t.Errorf("Expected status %q, got %q", "ok", response.Status)
		}

		if response.Version != "1.0.0" {
			t.Errorf("Expected version %q, got %q", "1.0.0", response.Version)
		}
	})

	t.Run("can be called multiple times", func(t *testing.T) {
		db := mockDB{
			listVersesFn: func(ctx context.Context, fn func(date, title, verse string)) error {
				return nil
			},
		}

		app := App{
			logger: logger,
			db:     db,
		}

		// Call health check multiple times
		for i := 0; i < 3; i++ {
			r := httptest.NewRequest("GET", "/health", nil)
			w := httptest.NewRecorder()

			app.healthHandler(w, r)

			if w.Code != http.StatusOK {
				t.Errorf("Call %d: Expected status code %d, got %d", i, http.StatusOK, w.Code)
			}
		}
	})
}

// loadRealTemplates loads the actual UI templates from the filesystem for testing
func loadRealTemplates() (*template.Template, error) {
	// Find the project root directory (assumes we're running from within the project)
	projectRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		return nil, err
	}

	// Paths to template files
	baseTemplatePath := filepath.Join(projectRoot, "ui", "html", "base.gohtml")
	homeTemplatePath := filepath.Join(projectRoot, "ui", "html", "pages", "home.gohtml")

	// Create new template with FuncMap
	tmpl := template.New("base").Funcs(template.FuncMap{
		"assetPath": func(path string) string { return "/dist/" + path },
	})

	// Parse the base template
	tmpl, err = tmpl.ParseFiles(baseTemplatePath)
	if err != nil {
		return nil, err
	}

	// Parse the home template
	tmpl, err = tmpl.ParseFiles(homeTemplatePath)
	if err != nil {
		return nil, err
	}

	return tmpl, nil
}

func TestBuildPageVerse(t *testing.T) {
	t.Run("builds page verse from content with title", func(t *testing.T) {
		content := "# Flexodus 3:16\nThou shalt not skip leg day\nFor gains eternal"
		date := "2025-04-26"

		result := buildPageVerse(content, date)

		if result.Date != date {
			t.Errorf("Expected date %q, got %q", date, result.Date)
		}

		expectedTitle := "Flexodus 3:16"
		if result.Title != expectedTitle {
			t.Errorf("Expected title %q, got %q", expectedTitle, result.Title)
		}

		expectedVerseLines := []string{
			"Thou shalt not skip leg day",
			"For gains eternal",
		}

		if len(result.Verse) != len(expectedVerseLines) {
			t.Errorf("Expected %d verse lines, got %d", len(expectedVerseLines), len(result.Verse))
			return
		}

		for i, line := range expectedVerseLines {
			if result.Verse[i] != line {
				t.Errorf("Expected verse line %d to be %q, got %q", i, line, result.Verse[i])
			}
		}
	})

	t.Run("handles content without # prefix", func(t *testing.T) {
		content := "Flexodus 3:16\nThou shalt not skip leg day"
		date := "2025-04-26"

		result := buildPageVerse(content, date)

		expectedTitle := "Flexodus 3:16"
		if result.Title != expectedTitle {
			t.Errorf("Expected title %q, got %q", expectedTitle, result.Title)
		}

		expectedVerseLines := []string{
			"Thou shalt not skip leg day",
		}

		if len(result.Verse) != len(expectedVerseLines) {
			t.Errorf("Expected %d verse lines, got %d", len(expectedVerseLines), len(result.Verse))
		}
	})

	t.Run("handles multiline content", func(t *testing.T) {
		content := "# Flexodus 3:16\nLine 1\nLine 2\nLine 3\nLine 4"
		date := "2025-04-26"

		result := buildPageVerse(content, date)

		expectedVerseLines := []string{
			"Line 1",
			"Line 2",
			"Line 3",
			"Line 4",
		}

		if len(result.Verse) != len(expectedVerseLines) {
			t.Errorf("Expected %d verse lines, got %d", len(expectedVerseLines), len(result.Verse))
		}
	})
}
