package http

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/jm96441n/ironscripture/ironscripture/store"
)

func (a App) InternalRoutes() http.Handler {
	router := http.NewServeMux()
	routes := []route{
		{
			path:    "POST /gen",
			handler: a.genHandler,
		},
	}

	applyRoutes(router, routes)
	return router
}

func (a App) genHandler(w http.ResponseWriter, r *http.Request) {
	logger := a.logger.With("handler", "genHandler")
	message, err := a.claudeClient.Messages.New(r.Context(), anthropic.MessageNewParams{
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{{
			Role: anthropic.MessageParamRoleUser,
			Content: []anthropic.ContentBlockParamUnion{{
				OfRequestTextBlock: &anthropic.TextBlockParam{Text: "Can you write me a verse from the swoley Bible a religious text about being a meathead at the gym?"},
			}},
		}},
		Model: anthropic.ModelClaude3_7SonnetLatest,
	})
	if err != nil {
		logger.ErrorContext(r.Context(), "Error generating message", slog.Any("err", err))
		http.Error(w, "Error generating message", http.StatusInternalServerError)
		return
	}

	body := message.Content[0].Text
	dateString := time.Now().Format("2006-01-02")

	title, verse := parseBody(body)

	a.db.CreateVerse(r.Context(), store.CreateVerseParams{
		Date:  dateString,
		Title: title,
		Verse: verse,
	})

	logger.InfoContext(r.Context(), "Generated message", slog.String("date", dateString), slog.String("message", body))
}

func parseBody(body string) (string, string) {
	lines := strings.Split(body, "\n")
	title, _ := strings.CutPrefix(lines[0], "# ")
	return title, strings.Join(lines[1:], "\n")
}
