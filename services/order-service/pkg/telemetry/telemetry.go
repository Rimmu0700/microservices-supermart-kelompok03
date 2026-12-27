// Package telemetry memasang tiga pilar observabilitas untuk satu service:
//   - Traces  : OpenTelemetry SDK -> OTLP gRPC -> Jaeger (service.name, W3C traceparent)
//   - Logs    : slog berformat JSON yang otomatis menyertakan trace_id dan span_id
//   - Metrics : Prometheus CounterVec + HistogramVec pada endpoint /metrics (port privat :9100)
package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

const ctxKey = "otel.ctx"

var serviceName = "unknown-service"

// Label metrik sengaja dibatasi (service, route/method, status/code) agar tidak high-cardinality:
// tidak ada user_id, order_id, maupun path mentah.
var (
	httpRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Jumlah request HTTP berdasarkan service, route, dan status.",
	}, []string{"service", "route", "status"})

	httpDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "Durasi pemrosesan request HTTP (detik).",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	}, []string{"service", "route", "status"})

	grpcRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "grpc_requests_total",
		Help: "Jumlah request gRPC berdasarkan service, method, dan kode status.",
	}, []string{"service", "method", "code"})

	grpcDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "grpc_request_duration_seconds",
		Help:    "Durasi pemrosesan request gRPC (detik).",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	}, []string{"service", "method", "code"})
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// Init menyiapkan logger JSON dan TracerProvider. Kembalian: fungsi shutdown untuk flush span.
func Init(service string) func(context.Context) error {
	serviceName = service
	slog.SetDefault(slog.New(traceHandler{slog.NewJSONHandler(os.Stdout, nil)}).With("service", service))

	noop := func(context.Context) error { return nil }
	if os.Getenv("OTEL_SDK_DISABLED") == "true" {
		return noop
	}

	endpoint := env("OTEL_EXPORTER_OTLP_ENDPOINT", "jaeger-svc:4317")
	endpoint = strings.TrimPrefix(strings.TrimPrefix(endpoint, "http://"), "https://")

	exp, err := otlptracegrpc.New(context.Background(),
		otlptracegrpc.WithEndpoint(endpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		slog.Error("gagal membuat OTLP exporter", "error", err)
		return noop
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp, sdktrace.WithBatchTimeout(time.Second)),
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", service))),
	)
	otel.SetTracerProvider(tp)
	// W3C Trace Context (header traceparent) + Baggage
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	slog.Info("OpenTelemetry aktif", "otlp_endpoint", endpoint)
	return tp.Shutdown
}

// ServeMetrics mengekspos /metrics pada port internal terpisah (tidak dirutekan gateway/Ingress).
func ServeMetrics(addr string) {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	go func() {
		if err := http.ListenAndServe(addr, mux); err != nil {
			slog.Error("server metrics berhenti", "error", err)
		}
	}()
}

// ---------------------------------------------------------------- slog + trace_id

type traceHandler struct{ slog.Handler }

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	return h.Handler.Handle(ctx, r)
}

func (h traceHandler) WithAttrs(a []slog.Attr) slog.Handler { return traceHandler{h.Handler.WithAttrs(a)} }
func (h traceHandler) WithGroup(n string) slog.Handler      { return traceHandler{h.Handler.WithGroup(n)} }

// ---------------------------------------------------------------- helper span

// Start membuat child span (custom span) dari context yang sedang aktif.
func Start(ctx context.Context, name string) (context.Context, trace.Span) {
	return otel.Tracer(serviceName).Start(ctx, name)
}

// Fail menandai span sebagai galat: span.RecordError(err) dan status codes.Error.
func Fail(span trace.Span, err error) {
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}

// SimulateDelay menahan eksekusi sebesar nilai (ms) pada environment variable tertentu.
// Dipakai untuk simulasi bottleneck pada Tugas 8 (mis. SLOW_QUERY_MS=1000); bawaan 0 = tidak ada jeda.
func SimulateDelay(envKey string) {
	if ms, err := strconv.Atoi(os.Getenv(envKey)); err == nil && ms > 0 {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
}

// Ctx mengambil context (berisi span aktif) yang disimpan middleware pada request Fiber.
func Ctx(c fiber.Ctx) context.Context {
	if v, ok := c.Locals(ctxKey).(context.Context); ok {
		return v
	}
	return context.Background()
}

// ---------------------------------------------------------------- middleware Fiber

// fiberCarrier membaca header request (traceparent, tracestate, baggage) untuk propagator.
type fiberCarrier struct{ c fiber.Ctx }

func (f fiberCarrier) Get(key string) string { return f.c.Get(key) }
func (f fiberCarrier) Set(key, value string) {}
func (f fiberCarrier) Keys() []string        { return nil }

func noisy(path string) bool {
	return path == "/api/v1/health" || path == "/metrics" || strings.HasPrefix(path, "/internal/replica/")
}

// Middleware: padanan otelhttp.NewHandler untuk Fiber v3 (otelfiber hanya mendukung Fiber v2).
// Meneruskan traceparent masuk, membuat server span, mencatat metrik, dan menulis log JSON ber-trace_id.
func Middleware(service string) fiber.Handler {
	tracer := otel.Tracer(service)
	return func(c fiber.Ctx) error {
		path := c.Path()
		if noisy(path) {
			return c.Next()
		}
		start := time.Now()
		ctx := otel.GetTextMapPropagator().Extract(context.Background(), fiberCarrier{c})
		ctx, span := tracer.Start(ctx, c.Method()+" "+path, trace.WithSpanKind(trace.SpanKindServer))
		c.Locals(ctxKey, ctx)

		err := c.Next()

		status := c.Response().StatusCode()
		var fe *fiber.Error
		if errors.As(err, &fe) {
			status = fe.Code
		}
		route := c.Route().Path
		if status == fiber.StatusNotFound {
			route = "unmatched"
		}
		code := strconv.Itoa(status)
		elapsed := time.Since(start)

		span.SetName(c.Method() + " " + route)
		span.SetAttributes(
			attribute.String("http.request.method", c.Method()),
			attribute.String("http.route", route),
			attribute.Int("http.response.status_code", status),
		)
		if err != nil {
			span.RecordError(err)
		}
		if status >= 500 || err != nil {
			span.SetStatus(codes.Error, "HTTP "+code)
		}
		span.End()

		httpRequests.WithLabelValues(service, route, code).Inc()
		httpDuration.WithLabelValues(service, route, code).Observe(elapsed.Seconds())

		level := slog.LevelInfo
		if status >= 500 {
			level = slog.LevelError
		} else if status >= 400 {
			level = slog.LevelWarn
		}
		slog.Log(ctx, level, "http_request",
			"method", c.Method(), "route", route, "status", status, "duration_ms", elapsed.Milliseconds())
		return err
	}
}

// ---------------------------------------------------------------- interceptor gRPC (metrik)

// GRPCMetrics mencatat jumlah dan durasi request gRPC (trace-nya ditangani otelgrpc StatsHandler).
func GRPCMetrics(service string) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		code := status.Code(err).String()
		grpcRequests.WithLabelValues(service, info.FullMethod, code).Inc()
		grpcDuration.WithLabelValues(service, info.FullMethod, code).Observe(time.Since(start).Seconds())
		return resp, err
	}
}
