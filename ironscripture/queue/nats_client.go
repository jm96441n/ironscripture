package queue

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/nats-io/nats.go"
)

type NATSClient struct {
	conn   *nats.Conn
	logger *slog.Logger
}

func NewNATSClient(logger *slog.Logger) (*NATSClient, error) {
	natsEndpoint := os.Getenv("NATS_ENDPOINT")
	if natsEndpoint == "" {
		natsEndpoint = nats.DefaultURL
	}

	logger.InfoContext(context.Background(), "connecting to NATS", slog.String("endpoint", natsEndpoint))
	conn, err := nats.Connect(natsEndpoint,
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
		nats.DisconnectErrHandler(func(nc *nats.Conn, err error) {
			logger.WarnContext(context.Background(), "disconnected from NATS", slog.Any("error", err))
		}),
		nats.ConnectHandler(func(nc *nats.Conn) {
			logger.InfoContext(context.Background(), "connected to NATS", slog.String("server", nc.ConnectedUrl()))
		}),
		nats.ReconnectHandler(func(nc *nats.Conn) {
			logger.InfoContext(context.Background(), "reconnected to NATS", slog.String("server", nc.ConnectedUrl()))
		}),
	)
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
