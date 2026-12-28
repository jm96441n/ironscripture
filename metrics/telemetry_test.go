package metrics

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/jm96441n/ironscripture/test"
)

func TestTelemetry_ShutdownStopsAtDeadline(t *testing.T) {
	// Accepts connections but never answers, like a collector that hangs.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	test.Ok(t, err, "failed to listen")
	defer l.Close()

	telemetry, err := NewTelemetry(t.Context(), Config{ServiceName: "test", CollectorEndpoint: l.Addr().String()})
	test.Ok(t, err, "failed to create telemetry")
	telemetry.Logger().Info("buffered log")
	_, span := telemetry.TracerProvider().Tracer("test").Start(t.Context(), "buffered span")
	span.End()

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = telemetry.Shutdown(ctx)
	test.Assert(t, err != nil, "expected an error because nothing could be flushed")
	test.Assert(t, time.Since(start) < 2*time.Second, "shutdown took %s", time.Since(start))
}
