package ironscripture

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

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
				test.Assert(t, errors.Is(err, ErrResponseRejected), "expected a rejected response error, got %v", err)
			} else {
				test.Ok(t, err, "failed to get response")
			}
			test.Assert(t, got == tc.want, "expected %q, got %q", tc.want, got)
			test.Assert(t, request.MaxTokens == maxTokens, "expected max_tokens %d, got %d", maxTokens, request.MaxTokens)
		})
	}
}

func TestClaudeClient_GetClaudeResponse_APIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"bad"}}`)
	}))
	t.Cleanup(server.Close)

	c := ClaudeClient{
		client: anthropic.NewClient(option.WithBaseURL(server.URL), option.WithAPIKey("test")),
		logger: slog.New(slog.DiscardHandler),
	}

	_, err := c.GetClaudeResponse(t.Context(), "prompt")
	test.Assert(t, err != nil, "expected an error")
	test.Assert(t, !errors.Is(err, ErrResponseRejected), "expected an API error not to match the rejected response error, got %v", err)
}

func TestClaudeClient_GetClaudeResponse_LogsMessageDetails(t *testing.T) {
	testCases := map[string]struct {
		message    string
		stopReason string
		levels     []string
	}{
		"accepted": {
			message:    `{"id":"msg_1","type":"message","stop_reason":"end_turn","usage":{"output_tokens":42},"content":[{"type":"text","text":"text"}]}`,
			stopReason: "end_turn",
			levels:     []string{"INFO"},
		},
		"rejected": {
			message:    `{"id":"msg_1","type":"message","stop_reason":"max_tokens","usage":{"output_tokens":42},"content":[]}`,
			stopReason: "max_tokens",
			levels:     []string{"INFO", "ERROR"},
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.message)
			}))
			t.Cleanup(server.Close)

			var logs bytes.Buffer
			c := ClaudeClient{
				client: anthropic.NewClient(option.WithBaseURL(server.URL), option.WithAPIKey("test")),
				logger: slog.New(slog.NewJSONHandler(&logs, nil)),
			}
			_, _ = c.GetClaudeResponse(t.Context(), "prompt")

			lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
			test.Assert(t, len(lines) == len(tc.levels), "expected %d log lines, got %q", len(tc.levels), lines)
			for i, line := range lines {
				var entry struct {
					Level        string `json:"level"`
					MessageID    string `json:"message_id"`
					OutputTokens int    `json:"output_tokens"`
					StopReason   string `json:"stop_reason"`
				}
				test.Ok(t, json.Unmarshal([]byte(line), &entry), "failed to decode log line")
				test.Assert(t, entry.Level == tc.levels[i], "expected level %s, got %s", tc.levels[i], entry.Level)
				test.Assert(t, entry.MessageID == "msg_1" && entry.OutputTokens == 42 && entry.StopReason == tc.stopReason, "unexpected log line %s", line)
			}
		})
	}
}
