package ironscripture

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
)

// maxTokens covers thinking as well as the verse itself. The SDK requires
// streaming for limits much higher than this.
const maxTokens = 16000

type ClaudeClient struct {
	client anthropic.Client
	logger *slog.Logger
}

func NewClaudeClient(logger *slog.Logger) ClaudeClient {
	return ClaudeClient{
		logger: logger,
		client: anthropic.NewClient(), // we can rely on the ANTHROPIC_API_KEY env var
	}
}

func (c ClaudeClient) GetClaudeResponse(ctx context.Context, prompt string) (string, error) {
	message, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		MaxTokens: maxTokens,
		Messages: []anthropic.MessageParam{{
			Role: anthropic.MessageParamRoleUser,
			Content: []anthropic.ContentBlockParamUnion{{
				OfText: &anthropic.TextBlockParam{Text: prompt},
			}},
		}},
		Model: "claude-sonnet-5-6", // SDK v1.84.0 has no constant for this model
	})
	if err != nil {
		c.logger.ErrorContext(ctx, "Error generating message", slog.Any("err", err))
		return "", err
	}

	body, err := responseText(message)
	if err != nil {
		c.logger.ErrorContext(ctx, "Unusable response from Claude", slog.Any("err", err))
		return "", err
	}

	return body, nil
}

// responseText joins the text blocks of a completed message, skipping other
// blocks such as thinking. It returns an error if the message did not run to
// completion or has no text.
func responseText(message *anthropic.Message) (string, error) {
	switch message.StopReason {
	case anthropic.StopReasonEndTurn:
	case anthropic.StopReasonRefusal:
		return "", fmt.Errorf("claude refused the request (category %q): %s", message.StopDetails.Category, message.StopDetails.Explanation)
	default:
		return "", fmt.Errorf("claude response is incomplete: stop reason %q", message.StopReason)
	}

	var text strings.Builder
	for _, block := range message.Content {
		if b, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(b.Text)
		}
	}

	if strings.TrimSpace(text.String()) == "" {
		return "", errors.New("claude response has no text")
	}

	return text.String(), nil
}
