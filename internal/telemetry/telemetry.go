// Package telemetry configures OpenTelemetry for a service: Prometheus metrics
// (served via the returned handler on /metrics) and optional OTLP trace export,
// enabled when OTEL_EXPORTER_OTLP_ENDPOINT is set.
package telemetry

import (
	"context"
	"errors"
	"net/http"
	"os"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// Provider holds the Prometheus metrics handler and a shutdown for the exporters.
type Provider struct {
	MetricsHandler http.Handler
	shutdown       []func(context.Context) error
}

// Setup installs global OpenTelemetry meter/tracer providers for serviceName. Metrics
// are always exported to Prometheus; traces are exported over OTLP/gRPC only when
// OTEL_EXPORTER_OTLP_ENDPOINT is set (otherwise tracing is a no-op).
func Setup(ctx context.Context, serviceName string) (*Provider, error) {
	res, err := resource.New(ctx, resource.WithAttributes(semconv.ServiceName(serviceName)))
	if err != nil {
		return nil, err
	}

	registry := prometheus.NewRegistry()
	metricExp, err := otelprom.New(otelprom.WithRegisterer(registry))
	if err != nil {
		return nil, err
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(metricExp), sdkmetric.WithResource(res))
	otel.SetMeterProvider(mp)

	p := &Provider{
		MetricsHandler: promhttp.HandlerFor(registry, promhttp.HandlerOpts{}),
		shutdown:       []func(context.Context) error{mp.Shutdown},
	}

	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" {
		traceExp, err := otlptracegrpc.New(ctx)
		if err != nil {
			return nil, err
		}
		tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(traceExp), sdktrace.WithResource(res))
		otel.SetTracerProvider(tp)
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
			propagation.TraceContext{}, propagation.Baggage{},
		))
		p.shutdown = append(p.shutdown, tp.Shutdown)
	}

	return p, nil
}

// Shutdown flushes and stops the exporters.
func (p *Provider) Shutdown(ctx context.Context) error {
	var err error
	for _, fn := range p.shutdown {
		err = errors.Join(err, fn(ctx))
	}
	return err
}
