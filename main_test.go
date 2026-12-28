package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/jm96441n/ironscripture/test"
)

type readerFunc func(ctx context.Context) error

func (f readerFunc) RunReader(ctx context.Context) error { return f(ctx) }

func waitForCancel(ctx context.Context) error {
	<-ctx.Done()
	return nil
}

// freeAddr returns a local address that nothing is listening on.
func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	test.Ok(t, err, "failed to listen")
	defer l.Close()
	return l.Addr().String()
}

// get requests addr, retrying until the server is up.
func get(addr string) error {
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		conn, err := net.Dial("tcp", addr)
		if err == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("server never started: %w", err)
		}
	}

	resp, err := http.Get("http://" + addr)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// waitForRequest blocks until inRequest is closed, and fails the test if serve
// returns first.
func waitForRequest(t *testing.T, inRequest <-chan struct{}, served <-chan error) {
	t.Helper()
	select {
	case <-inRequest:
	case err := <-served:
		t.Fatalf("serve returned before the request arrived: %v", err)
	}
}

func TestServe_WaitsForRequestsAndJobs(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	inRequest, finishRequest := make(chan struct{}), make(chan struct{})
	server := &http.Server{Addr: freeAddr(t), Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(inRequest)
		<-finishRequest
	})}

	jobCancelled, finishJob := make(chan struct{}), make(chan struct{})
	reader := readerFunc(func(ctx context.Context) error {
		<-ctx.Done()
		close(jobCancelled)
		<-finishJob
		return nil
	})

	served := make(chan error, 1)
	go func() { served <- serve(ctx, slog.New(slog.DiscardHandler), server, reader, 10*time.Second) }()

	requested := make(chan error, 1)
	go func() { requested <- get(server.Addr) }()
	waitForRequest(t, inRequest, served)

	cancel()
	<-jobCancelled // the job is told to stop while the request is still open

	stillServing := func(waitingFor string) {
		t.Helper()
		select {
		case err := <-served:
			t.Fatalf("serve returned before the %s finished: %v", waitingFor, err)
		case <-time.After(50 * time.Millisecond):
		}
	}
	stillServing("request")
	close(finishRequest)
	test.Ok(t, <-requested, "open request was cut off")
	stillServing("job")
	close(finishJob)
	test.Ok(t, <-served, "expected a clean shutdown")
}

func TestServe_StopsWaitingAfterTimeout(t *testing.T) {
	release := make(chan struct{})
	defer close(release)

	testCases := map[string]struct {
		handler http.HandlerFunc
		reader  readerFunc
		wantErr string
	}{
		"stuck job": {
			handler: func(http.ResponseWriter, *http.Request) {},
			reader:  func(context.Context) error { <-release; return nil },
			wantErr: "waiting for running jobs: context deadline exceeded",
		},
		"stuck request": {
			handler: func(http.ResponseWriter, *http.Request) { <-release },
			reader:  waitForCancel,
			wantErr: "waiting for open requests: context deadline exceeded",
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			inRequest := make(chan struct{})
			server := &http.Server{Addr: freeAddr(t), Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(inRequest)
				tc.handler(w, r)
			})}
			go get(server.Addr)

			served := make(chan error, 1)
			go func() { served <- serve(ctx, slog.New(slog.DiscardHandler), server, tc.reader, 50*time.Millisecond) }()
			waitForRequest(t, inRequest, served)
			cancel()

			select {
			case err := <-served:
				test.Assert(t, err != nil && err.Error() == tc.wantErr, "expected %q, got %v", tc.wantErr, err)
			case <-time.After(5 * time.Second):
				t.Fatal("serve did not stop waiting")
			}
		})
	}
}

func TestServe_ReturnsServerError(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	test.Ok(t, err, "failed to listen")
	defer l.Close()

	server := &http.Server{Addr: l.Addr().String()} // already in use
	err = serve(t.Context(), slog.New(slog.DiscardHandler), server, readerFunc(waitForCancel), 5*time.Second)
	test.Assert(t, err != nil, "expected the listen error")
	test.Assert(t, !errors.Is(err, context.DeadlineExceeded), "expected the reader to be cancelled, got %v", err)
}

func TestServe_KeepsServingWhenReaderFails(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	readerFailed := make(chan struct{})
	reader := readerFunc(func(context.Context) error {
		defer close(readerFailed)
		return errors.New("NATS client is not connected")
	})
	server := &http.Server{Addr: freeAddr(t), Handler: http.NotFoundHandler()}

	served := make(chan error, 1)
	go func() { served <- serve(ctx, slog.New(slog.DiscardHandler), server, reader, 5*time.Second) }()
	<-readerFailed

	test.Ok(t, get(server.Addr), "expected the server to keep running")

	cancel()
	test.Ok(t, <-served, "expected a clean shutdown")
}
