package queue

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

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

// spanIDHandler records the span that each log line belongs to.
type spanIDHandler struct {
	slog.Handler
	spanIDs *[]trace.SpanID
}

func (h spanIDHandler) Handle(ctx context.Context, _ slog.Record) error {
	*h.spanIDs = append(*h.spanIDs, trace.SpanContextFromContext(ctx).SpanID())
	return nil
}

func TestQueue_HandleMessageTracesJob(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	const subject = "test.trace_job"
	var jobSpanID trace.SpanID
	RegisterJob(subject, jobFunc(func(ctx context.Context, _ []byte) error {
		jobSpanID = trace.SpanContextFromContext(ctx).SpanID()
		return errors.New("no verse today")
	}))
	t.Cleanup(func() { jobRegistry.Delete(subject) })

	var logSpanIDs []trace.SpanID
	q := &Queue{logger: slog.New(spanIDHandler{slog.NewTextHandler(io.Discard, nil), &logSpanIDs})}
	q.handleMessage(t.Context(), &nats.Msg{Subject: subject})

	test.Assert(t, len(spans.Ended()) == 1, "expected one span, got %d", len(spans.Ended()))
	span := spans.Ended()[0]
	test.Equals(t, "process "+subject, span.Name())
	test.Equals(t, codes.Error, span.Status().Code)
	test.Equals(t, span.SpanContext().SpanID(), jobSpanID)
	test.Assert(t, len(logSpanIDs) == 2, "expected two log lines, got %d", len(logSpanIDs))
	for _, id := range logSpanIDs {
		test.Equals(t, span.SpanContext().SpanID(), id)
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

// natsDialer fails like a refused connection until it is told to connect.
type natsDialer struct {
	mu    sync.Mutex
	up    bool
	fails int
	conn  net.Conn
}

func (d *natsDialer) Dial(network, addr string) (net.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.up {
		d.fails++
		return nil, errors.New("connection refused")
	}
	conn, err := net.Dial(network, addr)
	d.conn = conn
	return conn, err
}

func (d *natsDialer) allow() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.up = true
}

// disconnect breaks the connection and makes later attempts fail.
func (d *natsDialer) disconnect() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.up, d.fails = false, 0
	d.conn.Close()
}

func (d *natsDialer) failures() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fails
}

// lockedBuffer is a log buffer that can be read while others write to it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestNATSClient_LogsFirstConnectFailureOfEachOutage(t *testing.T) {
	var logs lockedBuffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelError}))
	dialer := &natsDialer{}

	t.Setenv("NATS_ENDPOINT", startNATSServer(t))
	client, err := NewNATSClient(logger,
		nats.SetCustomDialer(dialer), nats.ReconnectWait(time.Millisecond), nats.ReconnectJitter(0, 0))
	test.Ok(t, err, "expected the client to keep trying")
	t.Cleanup(client.Close)

	assertFailuresLogged := func(want int) {
		t.Helper()
		waitFor(t, "failed attempts", func() bool { return dialer.failures() >= 10 })
		waitFor(t, "the failure to be logged", func() bool { return strings.Count(logs.String(), "\n") >= want })
		got := logs.String()
		test.Assert(t, strings.Count(got, "\n") == want, "expected %d log lines, got %s", want, got)
		test.Assert(t, strings.Count(got, "connection refused") == want, "expected the cause in each line, got %s", got)
	}
	assertFailuresLogged(1)

	dialer.allow()
	waitFor(t, "the connection", client.IsConnected)
	dialer.disconnect()
	assertFailuresLogged(2)
}

// startRejectingNATSServer runs a server that answers every login with the given
// error. It returns the server's URL.
func startRejectingNATSServer(t *testing.T, authErr string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	test.Ok(t, err, "failed to listen")
	t.Cleanup(func() { l.Close() })

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(conn, "INFO {\"server_id\":\"test\",\"max_payload\":1048576}\r\n")
			lines := bufio.NewScanner(conn)
			for lines.Scan() {
				if lines.Text() == "PING" {
					fmt.Fprintf(conn, "-ERR '%s'\r\n", authErr)
					break
				}
			}
			conn.Close()
		}
	}()

	return "nats://" + l.Addr().String()
}

func TestNATSClient_LogsRejectedLoginAfterRefusedConnection(t *testing.T) {
	for _, authErr := range []string{
		"Authorization Violation",
		"User Authentication Expired",
		"User Authentication Revoked",
		"Account Authentication Expired",
	} {
		t.Run(authErr, func(t *testing.T) {
			var logs lockedBuffer
			logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelError}))
			dialer := &natsDialer{}

			t.Setenv("NATS_ENDPOINT", startRejectingNATSServer(t, authErr))
			client, err := NewNATSClient(logger,
				nats.SetCustomDialer(dialer), nats.ReconnectWait(time.Millisecond), nats.ReconnectJitter(0, 0))
			test.Ok(t, err, "expected the client to keep trying")
			t.Cleanup(client.Close)
			waitFor(t, "the refused connection to be logged", func() bool {
				return strings.Contains(logs.String(), "connection refused")
			})

			dialer.allow()
			waitFor(t, "the client to give up", client.conn.IsClosed)
			waitFor(t, "both rejections to be logged", func() bool {
				return strings.Count(logs.String(), authErr) == 2
			})
		})
	}
}

func TestConnectFailureLogger(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		l := &connectFailureLogger{logger: slog.New(slog.NewTextHandler(&logs, nil))}
		assertLines := func(want int, when string) {
			t.Helper()
			got := strings.Count(logs.String(), "\n")
			test.Assert(t, got == want, "%s: expected %d log lines, got %d", when, want, got)
		}
		refused := errors.New("connection refused")

		l.failed(nats.ErrNoServers)
		assertLines(0, "error without a cause")
		l.failed(refused)
		assertLines(1, "first failure")

		time.Sleep(connectFailureLogInterval - time.Second)
		l.failed(refused)
		assertLines(1, "within the interval")
		time.Sleep(time.Second)
		l.failed(refused)
		assertLines(2, "after the interval")

		l.connected()
		l.failed(refused)
		assertLines(3, "new outage")

		for i, authErr := range []error{
			nats.ErrAuthorization, nats.ErrAuthExpired, nats.ErrAuthRevoked, nats.ErrAccountAuthExpired,
		} {
			l.failed(authErr)
			assertLines(4+i, "auth error within the interval")
			test.Assert(t, strings.Contains(logs.String(), authErr.Error()), "expected %q to be logged", authErr)
		}
	})
}

func TestQueue_StartJobAfterStop(t *testing.T) {
	q := &Queue{}
	test.Assert(t, q.startJob(), "expected a job to start")
	q.jobs.Done()

	q.stopJobs()
	test.Assert(t, !q.startJob(), "expected no job to start once the queue is stopping")
}
