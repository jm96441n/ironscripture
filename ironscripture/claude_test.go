package ironscripture

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/jm96441n/ironscripture/test"
)

func TestClaudeClient_GetClaudeResponse(t *testing.T) {
	const thinking = `{"type":"thinking","thinking":"","signature":"sig"}`

	testCases := map[string]struct {
		message string
		want    string
		wantErr string
	}{
		"text only": {
			message: `{"type":"message","stop_reason":"end_turn","content":[{"type":"text","text":"# Title\n\nVerse"}]}`,
			want:    "# Title\n\nVerse",
		},
		"thinking block before text": {
			message: `{"type":"message","stop_reason":"end_turn","content":[` + thinking + `,{"type":"text","text":"# Title\n\nVerse"}]}`,
			want:    "# Title\n\nVerse",
		},
		"text split across blocks": {
			message: `{"type":"message","stop_reason":"end_turn","content":[{"type":"text","text":"# Title\n\n"},` + thinking + `,{"type":"text","text":"Verse"}]}`,
			want:    "# Title\n\nVerse",
		},
		"empty content": {
			message: `{"type":"message","stop_reason":"end_turn","content":[]}`,
			wantErr: "no text",
		},
		"thinking block only": {
			message: `{"type":"message","stop_reason":"end_turn","content":[` + thinking + `]}`,
			wantErr: "no text",
		},
		"blank text": {
			message: `{"type":"message","stop_reason":"end_turn","content":[{"type":"text","text":" \n"}]}`,
			wantErr: "no text",
		},
		"refusal": {
			message: `{"type":"message","stop_reason":"refusal","stop_details":{"type":"refusal","category":"bio","explanation":"declined"},"content":[{"type":"text","text":"# Title"}]}`,
			wantErr: `refused the request (category "bio"): declined`,
		},
		"cut off at max_tokens": {
			message: `{"type":"message","stop_reason":"max_tokens","content":[{"type":"text","text":"# Title\n\nVer"}]}`,
			wantErr: `stop reason "max_tokens"`,
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var request struct {
				MaxTokens int `json:"max_tokens"`
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("failed to decode request: %v", err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.message)
			}))
			t.Cleanup(server.Close)

			c := ClaudeClient{
				client: anthropic.NewClient(option.WithBaseURL(server.URL), option.WithAPIKey("test")),
				logger: slog.New(slog.DiscardHandler),
			}

			got, err := c.GetClaudeResponse(t.Context(), "prompt")
			if tc.wantErr != "" {
				test.Assert(t, err != nil && strings.Contains(err.Error(), tc.wantErr), "expected error containing %q, got %v", tc.wantErr, err)
			} else {
				test.Ok(t, err, "failed to get response")
			}
			test.Assert(t, got == tc.want, "expected %q, got %q", tc.want, got)
			test.Assert(t, request.MaxTokens == maxTokens, "expected max_tokens %d, got %d", maxTokens, request.MaxTokens)
		})
	}
}
