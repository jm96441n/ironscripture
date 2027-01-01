package queue

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const (
	queueGroup = "ironscripture-workers"
)

type jobExecutor interface {
	Run(ctx context.Context, body []byte) error
}

var jobRegistry = &sync.Map{}

func RegisterJob(subject string, job jobExecutor) {
	jobRegistry.Store(subject, job)
}

type Queue struct {
	natsClient *NATSClient
	logger     *slog.Logger
	subs       []*nats.Subscription
	mu         sync.Mutex

	jobsMu   sync.Mutex // guards stopping, and stops jobs from starting during jobs.Wait
	stopping bool
	jobs     sync.WaitGroup
}

func New(logger *slog.Logger) (*Queue, error) {
	natsClient, err := NewNATSClient(logger)
	if err != nil {
		return nil, err
	}

	return &Queue{
		natsClient: natsClient,
		logger:     logger.With("component", "queue_reader"),
		subs:       make([]*nats.Subscription, 0),
	}, nil
}

// RunReader runs registered jobs as messages arrive, until ctx is done. It then
// closes the queue and waits for running jobs to return. Jobs get ctx, so they
// see the cancellation, but the wait has no time limit.
func (q *Queue) RunReader(ctx context.Context) error {
	logger := q.logger.With("component", "queue_initializer")
	logger.InfoContext(ctx, "initializing queue reader")

	subjects := make([]string, 0)
	jobRegistry.Range(func(key, _ interface{}) bool {
		subject, ok := key.(string)
		if !ok {
			panic("Non string key in job registry")
		}
		subjects = append(subjects, subject)
		return true
	})

	// Start listening on queues with the ironscripture-workers group
	err := q.StartListening(ctx, subjects, queueGroup, func(msg *nats.Msg) {
		if !q.startJob() {
			q.logger.WarnContext(ctx, "dropped message during shutdown", slog.String("subject", msg.Subject))
			return
		}
		defer q.jobs.Done()
		q.handleMessage(ctx, msg)
	})
	if err != nil {
		logger.ErrorContext(ctx, "failed to start listening on queues", slog.Any("error", err))
		return err
	}

	logger.InfoContext(ctx, "registered all queue subscriptions")

	// Keep the goroutine alive
	<-ctx.Done()
	logger.InfoContext(ctx, "shutting down queue reader")
	q.stopJobs()
	// Unsubscribe before waiting, so that new messages go to another worker.
	q.Close()
	q.jobs.Wait()
	logger.InfoContext(ctx, "queue reader shut down")
	return nil
}

// startJob reports whether a job may start. If so, the caller must call
// q.jobs.Done when the job returns.
func (q *Queue) startJob() bool {
	q.jobsMu.Lock()
	defer q.jobsMu.Unlock()

	if q.stopping {
		return false
	}
	q.jobs.Add(1)
	return true
}

func (q *Queue) stopJobs() {
	q.jobsMu.Lock()
	defer q.jobsMu.Unlock()
	q.stopping = true
}

// handleMessage runs the job registered for the message's subject. Core NATS does
// not redeliver messages, so a job error is only logged. The span links the job's
// logs and requests in one trace.
func (qr *Queue) handleMessage(ctx context.Context, msg *nats.Msg) {
	ctx, span := otel.Tracer("queue").Start(ctx, "process "+msg.Subject, trace.WithSpanKind(trace.SpanKindConsumer))
	defer span.End()

	qr.logger.InfoContext(ctx, "received message",
		slog.String("subject", msg.Subject),
		slog.String("data", string(msg.Data)))

	job, ok := qr.getJob(ctx, msg.Subject)
	if !ok {
		return
	}

	if err := job.Run(ctx, msg.Data); err != nil {
		span.SetStatus(codes.Error, err.Error())
		qr.logger.ErrorContext(ctx, "job failed",
			slog.String("subject", msg.Subject),
			slog.Any("error", err))
	}
}

func (qr *Queue) getJob(ctx context.Context, subject string) (jobExecutor, bool) {
	mapJob, ok := jobRegistry.Load(subject)
	if !ok {
		qr.logger.WarnContext(ctx, "unknown subject", slog.String("subject", subject))
		return nil, false
	}

	job, ok := mapJob.(jobExecutor)
	if !ok {
		qr.logger.WarnContext(ctx, "unknown type in map", slog.String("type", fmt.Sprintf("%T", job)))
		return nil, false
	}

	return job, true
}

// StartListening subscribes to subjects and starts processing messages
func (qr *Queue) StartListening(ctx context.Context, subjects []string, queueGroup string, handler nats.MsgHandler) error {
	qr.mu.Lock()
	defer qr.mu.Unlock()

	// Debug connection status
	if qr.natsClient.conn == nil {
		qr.logger.ErrorContext(ctx, "NATS connection is nil")
		return fmt.Errorf("NATS connection is nil")
	}

	// The client keeps subscriptions made before it connects, and sends them to
	// the server once it does.
	if !qr.natsClient.IsConnected() {
		qr.logger.WarnContext(ctx, "NATS is not connected yet, subscriptions will start once it is")
	}

	connectionStatus := qr.natsClient.ConnectionStatus()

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

		qr.logger.InfoContext(ctx, "registered subscription",
			slog.String("subject", subject),
			slog.String("queue", queueGroup),
			slog.Int("queue_len", len(qr.subs)+1))

		qr.subs = append(qr.subs, sub)
	}

	return nil
}

// Close unsubscribes from all subscriptions and closes the NATS connection
func (qr *Queue) Close() {
	qr.mu.Lock()
	defer qr.mu.Unlock()

	for _, sub := range qr.subs {
		sub.Unsubscribe()
	}

	qr.natsClient.Close()
}
