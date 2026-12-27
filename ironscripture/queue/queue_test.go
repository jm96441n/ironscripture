package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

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
