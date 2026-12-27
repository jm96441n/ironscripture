package ironscripture

import (
	"context"
	"log/slog"

	"github.com/anthropics/anthropic-sdk-go"
)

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
		MaxTokens: 1024,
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

	body := message.Content[0].Text

	return body, nil
}
