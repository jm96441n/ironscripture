package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jm96441n/ironscripture/ironscripture/store"
	"github.com/jm96441n/ironscripture/ui"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestInstrumentedRoutesRecordsEachRequestOnce(t *testing.T) {
	testCases := map[string]struct {
		path       string
		wantRoute  string
		wantStatus int
	}{
		"home":         {path: "/", wantRoute: "/", wantStatus: http.StatusOK},
		"health":       {path: "/health", wantRoute: "/health", wantStatus: http.StatusOK},
		"verse":        {path: "/verse/2025-04-26", wantRoute: "/verse/{date}", wantStatus: http.StatusOK},
		"static asset": {path: "/dist/manifest.json", wantRoute: "/dist/", wantStatus: http.StatusOK},
		"unknown path": {path: "/nope", wantRoute: "/", wantStatus: http.StatusNotFound},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			exporter := tracetest.NewInMemoryExporter()
			tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
			reader := sdkmetric.NewManualReader()
			mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))

			// Production sets the global providers too, so instrumentation that
			// falls back to them has to be counted here.
			prevTP, prevMP := otel.GetTracerProvider(), otel.GetMeterProvider()
			otel.SetTracerProvider(tp)
			otel.SetMeterProvider(mp)
			t.Cleanup(func() {
				otel.SetTracerProvider(prevTP)
				otel.SetMeterProvider(prevMP)
			})

			db := mockDB{
				listVersesFn: func(context.Context, func(date, title, verse string), store.ListOrdering) error {
					return nil
				},
				getVerseFn: func(_ context.Context, date string, fn func(date, title, verse string)) error {
					fn(date, "Flexodus 3:16", "Thou shalt not skip leg day")
					return nil
				},
			}
			app, err := NewApp(slog.New(slog.DiscardHandler), db, ui.TemplateFS, "")
			if err != nil {
				t.Fatalf("Failed to create app: %v", err)
			}

			w := httptest.NewRecorder()
			app.InstrumentedRoutes(tp, mp).ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if w.Code != tc.wantStatus {
				t.Fatalf("Expected status code %d, got %d", tc.wantStatus, w.Code)
			}

			var serverSpans []tracetest.SpanStub
			for _, s := range exporter.GetSpans() {
				if s.SpanKind == trace.SpanKindServer {
					serverSpans = append(serverSpans, s)
				}
			}
			if len(serverSpans) != 1 {
				t.Fatalf("Expected 1 server span, got %d", len(serverSpans))
			}
			span := serverSpans[0]
			if want := "GET " + tc.wantRoute; span.Name != want {
				t.Errorf("Expected span name %q, got %q", want, span.Name)
			}
			assertRoute(t, "span", attribute.NewSet(span.Attributes...), tc.wantRoute)

			points := requestDurationPoints(t, reader)
			if len(points) != 1 {
				t.Fatalf("Expected 1 http.server.request.duration data point, got %d", len(points))
			}
			if points[0].Count != 1 {
				t.Errorf("Expected 1 http.server.request.duration measurement, got %d", points[0].Count)
			}
			assertRoute(t, "metric", points[0].Attributes, tc.wantRoute)
		})
	}
}

func assertRoute(t *testing.T, signal string, attrs attribute.Set, want string) {
	t.Helper()

	got, ok := attrs.Value("http.route")
	if !ok {
		t.Errorf("Expected %s to have an http.route attribute", signal)
		return
	}
	if got.AsString() != want {
		t.Errorf("Expected %s http.route %q, got %q", signal, want, got.AsString())
	}
}

func requestDurationPoints(t *testing.T, reader sdkmetric.Reader) []metricdata.HistogramDataPoint[float64] {
	t.Helper()

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("Failed to collect metrics: %v", err)
	}

	var points []metricdata.HistogramDataPoint[float64]
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "http.server.request.duration" {
				continue
			}
			h, ok := m.Data.(metricdata.Histogram[float64])
			if !ok {
				t.Fatalf("Expected a float64 histogram, got %T", m.Data)
			}
			points = append(points, h.DataPoints...)
		}
	}
	return points
}
