package queue

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

// connectFailureLogInterval is the shortest time between logs of failed
// connection attempts in one outage. The client retries every 2 seconds.
const connectFailureLogInterval = time.Minute

// connectFailureLogger logs failed connection attempts, at a limited rate. It
// has no lock, because nats.go runs a connection's callbacks one at a time.
type connectFailureLogger struct {
	logger     *slog.Logger
	lastLogged time.Time // zero if nothing was logged in this outage
}

func (l *connectFailureLogger) failed(err error) {
	// nats.go reports a refused first attempt as ErrNoServers, which hides the
	// cause. The retry that follows reports the real error.
	if errors.Is(err, nats.ErrNoServers) {
		return
	}
	// Auth errors skip the limit, because nats.go gives up after a few of them.
	if !isAuthError(err) && !l.lastLogged.IsZero() && time.Since(l.lastLogged) < connectFailureLogInterval {
		return
	}
	l.lastLogged = time.Now()
	l.logger.ErrorContext(context.Background(), "failed to connect to NATS", slog.Any("error", err))
}

// isAuthError reports whether the server rejected the login. It compares text,
// because the callback gets the server's own message. For an expired or revoked
// user, errors.Is does not match that to nats.ErrAuthExpired or ErrAuthRevoked.
func isAuthError(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "authorization violation") ||
		strings.Contains(msg, "authentication expired") ||
		strings.Contains(msg, "authentication revoked")
}

// connected ends the outage, so that the first failure of the next one is logged.
func (l *connectFailureLogger) connected() {
	l.lastLogged = time.Time{}
}

type NATSClient struct {
	conn   *nats.Conn
	logger *slog.Logger
}

// NewNATSClient connects to NATS_ENDPOINT. If NATS is down, it returns a client
// that keeps trying to connect, until a server rejects the login twice in a row
// with the same error. The given options override the default ones.
func NewNATSClient(logger *slog.Logger, options ...nats.Option) (*NATSClient, error) {
	natsEndpoint := os.Getenv("NATS_ENDPOINT")
	if natsEndpoint == "" {
		natsEndpoint = nats.DefaultURL
	}

	logger.InfoContext(context.Background(), "connecting to NATS", slog.String("endpoint", natsEndpoint))
	failures := &connectFailureLogger{logger: logger}
	options = append([]nats.Option{
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2 * time.Second),
		nats.DisconnectErrHandler(func(nc *nats.Conn, err error) {
			logger.WarnContext(context.Background(), "disconnected from NATS", slog.Any("error", err))
		}),
		nats.ReconnectErrHandler(func(_ *nats.Conn, err error) {
			failures.failed(err)
		}),
		nats.ConnectHandler(func(nc *nats.Conn) {
			failures.connected()
			logger.InfoContext(context.Background(), "connected to NATS", slog.String("server", nc.ConnectedUrl()))
		}),
		nats.ReconnectHandler(func(nc *nats.Conn) {
			failures.connected()
			logger.InfoContext(context.Background(), "reconnected to NATS", slog.String("server", nc.ConnectedUrl()))
		}),
	}, options...)
	conn, err := nats.Connect(natsEndpoint, options...)
	if err != nil {
		return nil, err
	}

	logger.InfoContext(context.Background(), "conn status", slog.Bool("IsConnected", conn.IsConnected()))

	return &NATSClient{
		conn:   conn,
		logger: logger,
	}, nil
}

func (n *NATSClient) Close() {
	if n.conn != nil {
		n.conn.Close()
	}
}

func (n *NATSClient) IsConnected() bool {
	if n.conn == nil {
		return false
	}

	return n.conn.IsConnected()
}

func (n *NATSClient) ConnectionStatus() string {
	connectionStatus := "not connected"
	if n.conn != nil && n.conn.IsConnected() {
		connectionStatus = "connected"
	}
	return connectionStatus
}

// SubscribeToQueue subscribes to a subject with a queue group and processes messages
func (n *NATSClient) SubscribeToQueue(subject, queueGroup string, handler nats.MsgHandler) (*nats.Subscription, error) {
	n.logger.InfoContext(context.Background(), "subscribing to queue",
		slog.String("subject", subject),
		slog.String("queue", queueGroup))

	return n.conn.QueueSubscribe(subject, queueGroup, handler)
}

// PublishMessage publishes a message to a subject
func (n *NATSClient) PublishMessage(subject string, data []byte) error {
	n.logger.InfoContext(context.Background(), "publishing message",
		slog.String("subject", subject),
		slog.Int("data_size", len(data)))

	return n.conn.Publish(subject, data)
}
