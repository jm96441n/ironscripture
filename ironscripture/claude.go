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

// ErrResponseRejected matches errors for messages that Claude returned but that
// have no usable text. Another request may succeed.
var ErrResponseRejected = errors.New("claude response rejected")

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

	// Logged for every response because callers may still reject the text.
	logger := c.logger.With(
		slog.String("message_id", message.ID),
		slog.Int64("output_tokens", message.Usage.OutputTokens),
		slog.String("stop_reason", string(message.StopReason)),
	)
	logger.InfoContext(ctx, "Received response from Claude")

	body, err := responseText(message)
	if err != nil {
		logger.ErrorContext(ctx, "Unusable response from Claude", slog.Any("err", err))
		return "", err
	}

	return body, nil
}

// responseText joins the text blocks of a completed message, skipping other
// blocks such as thinking. It returns an error matching ErrResponseRejected if
// the message did not run to completion or has no text.
func responseText(message *anthropic.Message) (string, error) {
	switch message.StopReason {
	case anthropic.StopReasonEndTurn:
	case anthropic.StopReasonRefusal:
		return "", fmt.Errorf("%w: refused the request (category %q): %s", ErrResponseRejected, message.StopDetails.Category, message.StopDetails.Explanation)
	default:
		return "", fmt.Errorf("%w: incomplete, stop reason %q", ErrResponseRejected, message.StopReason)
	}

	var text strings.Builder
	for _, block := range message.Content {
		if b, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(b.Text)
		}
	}

	if strings.TrimSpace(text.String()) == "" {
		return "", fmt.Errorf("%w: no text", ErrResponseRejected)
	}

	return text.String(), nil
}
