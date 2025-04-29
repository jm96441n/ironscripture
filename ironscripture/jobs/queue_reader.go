package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/nats-io/nats.go"
)

const (
	queueGroup = "ironscripture-workers"

	verseSubject = "ironscripture.verses.generate" // For generating new verses
)

// Define subjects to listen on
var subjects = []string{
	verseSubject,
}

type QueueReader struct {
	natsClient  *NATSClient
	logger      *slog.Logger
	subs        []*nats.Subscription
	mu          sync.Mutex
	newVerseJob GenerateVerseJob
}

func NewQueueReader(logger *slog.Logger, verseJob GenerateVerseJob) (*QueueReader, error) {
	natsClient, err := NewNATSClient(logger)
	if err != nil {
		return nil, err
	}

	return &QueueReader{
		natsClient:  natsClient,
		logger:      logger.With("component", "queue_reader"),
		subs:        make([]*nats.Subscription, 0),
		newVerseJob: verseJob,
	}, nil
}

func (q *QueueReader) Run(ctx context.Context) {
	logger := q.logger.With("component", "queue_initializer")
	logger.InfoContext(ctx, "initializing queue reader")

	// Start listening on queues with the ironscripture-workers group
	err := q.StartListening(ctx, subjects, queueGroup, func(msg *nats.Msg) {
		logger.InfoContext(ctx, "received message",
			slog.String("subject", msg.Subject),
			slog.String("data", string(msg.Data)))

		// Process message based on subject
		switch msg.Subject {
		case verseSubject:
			// Handle verse generation request
			logger.InfoContext(ctx, "processing verse generation request")
			err := q.newVerseJob.newVerse(ctx)
			if err != nil {
				logger.ErrorContext(ctx, "failed to generate verse", slog.Any("error", err))
			}

		default:
			logger.WarnContext(ctx, "unknown subject", slog.String("subject", msg.Subject))
		}
	})
	if err != nil {
		logger.ErrorContext(ctx, "failed to start listening on queues", slog.Any("error", err))
		return
	}

	logger.InfoContext(ctx, "successfully started listening on queues")

	// Keep the goroutine alive
	<-ctx.Done()
	logger.InfoContext(ctx, "shutting down queue reader")
}

// StartListening subscribes to subjects and starts processing messages
func (qr *QueueReader) StartListening(ctx context.Context, subjects []string, queueGroup string, handler nats.MsgHandler) error {
	qr.mu.Lock()
	defer qr.mu.Unlock()

	// Debug connection status
	if qr.natsClient.conn == nil {
		qr.logger.ErrorContext(ctx, "NATS connection is nil")
		return fmt.Errorf("NATS connection is nil")
	}

	connectionStatus := "not connected"
	if qr.natsClient.conn.IsConnected() {
		connectionStatus = "connected"
	}
	qr.logger.InfoContext(ctx, "NATS connection status",
		slog.String("status", connectionStatus),
		slog.String("server", qr.natsClient.conn.ConnectedUrl()))

	for _, subject := range subjects {
		qr.logger.InfoContext(ctx, "starting listener",
			slog.String("subject", subject),
			slog.String("queue", queueGroup))

		sub, err := qr.natsClient.SubscribeToQueue(subject, queueGroup, handler)
		if err != nil {
			qr.logger.ErrorContext(ctx, "failed to subscribe",
				slog.String("subject", subject),
				slog.Any("error", err))
			return err
		}

		qr.logger.InfoContext(ctx, "successfully subscribed",
			slog.String("subject", subject),
			slog.String("queue", queueGroup),
			slog.Int("queue_len", len(qr.subs)+1))

		qr.subs = append(qr.subs, sub)
	}

	return nil
}

// ListMessages subscribes to a subject and logs all messages without processing them
func (qr *QueueReader) ListMessages(ctx context.Context, subject string) error {
	qr.logger.InfoContext(ctx, "listing messages for subject", slog.String("subject", subject))

	sub, err := qr.natsClient.conn.Subscribe(subject, func(msg *nats.Msg) {
		qr.logger.InfoContext(ctx, "received message",
			slog.String("subject", msg.Subject),
			slog.String("reply", msg.Reply),
			slog.String("data", string(msg.Data)))
	})
	if err != nil {
		return err
	}

	qr.mu.Lock()
	qr.subs = append(qr.subs, sub)
	qr.mu.Unlock()

	return nil
}

// GetQueueStats returns statistics about the connected queues
func (qr *QueueReader) GetQueueStats() map[string]interface{} {
	stats := qr.natsClient.conn.Stats()

	return map[string]interface{}{
		"in_msgs":     stats.InMsgs,
		"out_msgs":    stats.OutMsgs,
		"in_bytes":    stats.InBytes,
		"out_bytes":   stats.OutBytes,
		"reconnects":  stats.Reconnects,
		"connections": 1,
	}
}

// Close unsubscribes from all subscriptions and closes the NATS connection
func (qr *QueueReader) Close() {
	qr.mu.Lock()
	defer qr.mu.Unlock()

	for _, sub := range qr.subs {
		sub.Unsubscribe()
	}

	qr.natsClient.Close()
}

