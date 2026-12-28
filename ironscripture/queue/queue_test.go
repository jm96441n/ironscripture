package queue

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/jm96441n/ironscripture/test"
)

type jobFunc func(ctx context.Context, body []byte) error

func (f jobFunc) Run(ctx context.Context, body []byte) error {
	return f(ctx, body)
}

func TestQueue_HandleMessage(t *testing.T) {
	testCases := map[string]struct {
		jobErr  error
		wantLog bool
	}{
		"job error is logged":         {jobErr: errors.New("no verse today"), wantLog: true},
		"successful job logs nothing": {},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			const subject = "test.handle_message"
			var gotBody string
			RegisterJob(subject, jobFunc(func(_ context.Context, body []byte) error {
				gotBody = string(body)
				return tc.jobErr
			}))
			t.Cleanup(func() { jobRegistry.Delete(subject) })

			var logs bytes.Buffer
			q := &Queue{logger: slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelError}))}
			q.handleMessage(t.Context(), &nats.Msg{Subject: subject, Data: []byte("body")})

			test.Assert(t, gotBody == "body", "expected the job to get the message data, got %q", gotBody)
			if !tc.wantLog {
				test.Assert(t, logs.Len() == 0, "expected no error logs, got %s", logs.String())
				return
			}

			var entry struct {
				Subject string `json:"subject"`
				Error   string `json:"error"`
			}
			test.Ok(t, json.Unmarshal(logs.Bytes(), &entry), "failed to decode log line")
			test.Assert(t, entry.Subject == subject, "expected the subject to be logged, got %q", entry.Subject)
			test.Assert(t, strings.Contains(entry.Error, tc.jobErr.Error()), "expected the job error to be logged, got %q", entry.Error)
		})
	}
}

// startNATSServer runs a server that speaks just enough of the NATS protocol to
// deliver a message to each subscription. It returns the server's URL.
func startNATSServer(t *testing.T) string {
	t.Helper()
	return startNATSServerAt(t, "127.0.0.1:0")
}

// startNATSServerAt is startNATSServer with a chosen address.
func startNATSServerAt(t *testing.T, addr string) string {
	t.Helper()
	l, err := net.Listen("tcp", addr)
	test.Ok(t, err, "failed to listen")
	t.Cleanup(func() { l.Close() })

	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		fmt.Fprint(conn, "INFO {\"server_id\":\"test\",\"max_payload\":1048576}\r\n")
		lines := bufio.NewScanner(conn)
		for lines.Scan() {
			fields := strings.Fields(lines.Text())
			if len(fields) == 0 {
				continue
			}
			switch fields[0] {
			case "PING":
				fmt.Fprint(conn, "PONG\r\n")
			case "SUB": // SUB <subject> <queue group> <sid>
				fmt.Fprintf(conn, "MSG %s %s 4\r\nbody\r\n", fields[1], fields[3])
			}
		}
	}()

	return "nats://" + l.Addr().String()
}

func TestQueue_RunReaderWaitsForRunningJob(t *testing.T) {
	const subject = "test.run_reader"
	started, cancelled, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
	RegisterJob(subject, jobFunc(func(ctx context.Context, _ []byte) error {
		close(started)
		<-ctx.Done()
		close(cancelled)
		<-finish
		return ctx.Err()
	}))
	t.Cleanup(func() { jobRegistry.Delete(subject) })

	t.Setenv("NATS_ENDPOINT", startNATSServer(t))
	q, err := New(slog.New(slog.DiscardHandler))
	test.Ok(t, err, "failed to connect")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- q.RunReader(ctx) }()

	<-started
	cancel()
	<-cancelled

	select {
	case <-done:
		t.Fatal("RunReader returned while a job was running")
	case <-time.After(50 * time.Millisecond):
	}

	close(finish)
	test.Ok(t, <-done, "expected a clean stop")
}

// startReaderWithoutNATS runs a queue reader while nothing listens at the NATS
// address, and waits until it has subscribed to its one registered job. It
// returns the address, a function that stops the reader, and RunReader's result.
func startReaderWithoutNATS(t *testing.T) (string, context.CancelFunc, <-chan error) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	test.Ok(t, err, "failed to reserve an address")
	addr := l.Addr().String()
	test.Ok(t, l.Close(), "failed to free the address")

	t.Setenv("NATS_ENDPOINT", "nats://"+addr)
	q, err := New(slog.New(slog.DiscardHandler))
	test.Ok(t, err, "failed to create the queue")
	t.Cleanup(q.Close)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- q.RunReader(ctx) }()

	deadline := time.After(5 * time.Second)
	for q.natsClient.conn.NumSubscriptions() == 0 {
		select {
		case err := <-done:
			t.Fatalf("RunReader returned while NATS was down: %v", err)
		case <-deadline:
			t.Fatal("RunReader did not subscribe while NATS was down")
		case <-time.After(5 * time.Millisecond):
		}
	}
	test.Assert(t, !q.natsClient.IsConnected(), "expected NATS to be down")

	return addr, cancel, done
}

func TestQueue_RunReaderSubscribesOnceNATSIsUp(t *testing.T) {
	const subject = "test.nats_starts_late"
	received := make(chan string, 1)
	RegisterJob(subject, jobFunc(func(_ context.Context, body []byte) error {
		received <- string(body)
		return nil
	}))
	t.Cleanup(func() { jobRegistry.Delete(subject) })

	addr, cancel, done := startReaderWithoutNATS(t)
	startNATSServerAt(t, addr)

	select {
	case body := <-received:
		test.Equals(t, "body", body)
	case <-time.After(10 * time.Second): // the client retries every 2 seconds
		t.Fatal("no message arrived after NATS came up")
	}

	cancel()
	test.Ok(t, <-done, "expected a clean stop")
}

func TestQueue_RunReaderStopsWhileNATSIsDown(t *testing.T) {
	const subject = "test.nats_never_starts"
	RegisterJob(subject, jobFunc(func(context.Context, []byte) error { return nil }))
	t.Cleanup(func() { jobRegistry.Delete(subject) })

	_, cancel, done := startReaderWithoutNATS(t)
	cancel()

	select {
	case err := <-done:
		test.Ok(t, err, "expected a clean stop")
	case <-time.After(5 * time.Second):
		t.Fatal("RunReader did not stop while NATS was down")
	}
}

func TestQueue_StartJobAfterStop(t *testing.T) {
	q := &Queue{}
	test.Assert(t, q.startJob(), "expected a job to start")
	q.jobs.Done()

	q.stopJobs()
	test.Assert(t, !q.startJob(), "expected no job to start once the queue is stopping")
}
