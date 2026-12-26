package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/neatplatform/mint/config"
	"github.com/neatplatform/mint/database/pg"
	"github.com/neatplatform/mint/grace"
	"github.com/neatplatform/mint/health"
	"github.com/neatplatform/mint/telemetry"

	grpctelemetry "github.com/neatplatform/mint/telemetry/grpc"

	"grpc-service-layered/metadata"

	filecontent "grpc-service-layered/internal/client/content"
	filecontroller "grpc-service-layered/internal/controller/file"
	filehandler "grpc-service-layered/internal/handler/file"
	fileserver "grpc-service-layered/internal/server/file"
	systemserver "grpc-service-layered/internal/server/system"
	filemetadata "grpc-service-layered/internal/store/metadata"
)

const (
	exitFailure = 1

	healthCheckTimeout      = 5 * time.Second
	probeCloseTimeout       = 10 * time.Second
	gracefulShutdownTimeout = 30 * time.Second

	postgresConnectTimeout  = 5 * time.Second
	postgresMaxConns        = 10
	postgresMinConns        = 2
	postgresMaxConnLifetime = 30 * time.Minute
	postgresMaxConnIdleTime = 5 * time.Minute
)

// Configurations
var c = struct {
	Name                 string
	Environment          string
	Region               string
	ServicePort          uint16
	SystemPort           uint16
	LogLevel             string
	OTLP_GRPC_ENDPOINT   string
	OTLP_HTTP_ENDPOINT   string
	POSTGRES_HOST        string
	POSTGRES_PORT        uint16
	POSTGRES_USER        string
	POSTGRES_PASSWORD    string
	POSTGRES_DATABASE    string
	POSTGRES_SSLMode     string
	POSTGRES_SSLRootCert string
	POSTGRES_SSLCert     string
	POSTGRES_SSLKey      string
	S3_ACCESS_KEY        string
	S3_SECRET_KEY        string
	S3_ENDPOINT          string
	S3_REGION            string
	S3_BUCKET            string
}{
	// Defaults
	Name:        "grpc-service-layered",
	Environment: "local",
	Region:      "local",
	ServicePort: 8080,
	SystemPort:  9090,
	LogLevel:    "debug",
}

func main() {
	// os.Exit does not run deferred functions.
	// Keep all logic and defers in run, so cleanup completes before the process exits.
	os.Exit(run())
}

func run() int {
	ctx := context.Background()

	// The error is safe to ignore:
	// Pick only fails if its argument is not a pointer to a struct.
	_ = config.Pick(&c)

	probeOpts := []telemetry.Option{
		telemetry.WithMetadata(c.Name, metadata.Version, map[string]any{
			"environment": c.Environment,
			"region":      c.Region,
		}),
		telemetry.WithStdoutLogger(c.LogLevel),
		telemetry.WithOpenTelemetryMeter(),
	}

	// Enable tracing only if an OpenTelemetry Protocol (OTLP) endpoint is configured.
	// TLS connection is disabled assuming the collector runs as a sidecar in the same pod.
	if c.OTLP_GRPC_ENDPOINT != "" {
		probeOpts = append(probeOpts,
			telemetry.WithOpenTelemetryTracerGRPC(c.OTLP_GRPC_ENDPOINT, nil),
		)
	} else if c.OTLP_HTTP_ENDPOINT != "" {
		probeOpts = append(probeOpts,
			telemetry.WithOpenTelemetryTracerHTTP(c.OTLP_HTTP_ENDPOINT, nil),
		)
	}

	// Create a new telemetry probe for logging, metrics, and tracing.
	probe := telemetry.NewProbe(probeOpts...)

	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), probeCloseTimeout)
		defer cancel()

		if err := probe.Close(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "failed to close telemetry probe:", err)
		}
	}()

	// Set the singleton probe.
	telemetry.SetProbe(probe)

	// Attach the logger, meter, and tracer to the context.
	ctx = telemetry.ContextWithLogger(ctx, probe.Logger())
	ctx = telemetry.ContextWithMeter(ctx, probe.Meter())
	ctx = telemetry.ContextWithTracer(ctx, probe.Tracer())

	// CREATE STORES

	metadataStore, err := filemetadata.New(probe, pg.Config{
		Host:            c.POSTGRES_HOST,
		Port:            c.POSTGRES_PORT,
		User:            c.POSTGRES_USER,
		Password:        c.POSTGRES_PASSWORD,
		Database:        c.POSTGRES_DATABASE,
		SSLMode:         c.POSTGRES_SSLMode,
		SSLRootCert:     c.POSTGRES_SSLRootCert,
		SSLCert:         c.POSTGRES_SSLCert,
		SSLKey:          c.POSTGRES_SSLKey,
		ConnectTimeout:  postgresConnectTimeout,
		MaxConns:        postgresMaxConns,
		MinConns:        postgresMinConns,
		MaxConnLifetime: postgresMaxConnLifetime,
		MaxConnIdleTime: postgresMaxConnIdleTime,
	})

	if err != nil {
		probe.Logger().Error("failed to create metadata store", "error", err)
		return exitFailure
	}

	// CREATE CLIENTS

	contentClient, err := filecontent.New(probe, filecontent.Config{
		AccessKey: c.S3_ACCESS_KEY,
		SecretKey: c.S3_SECRET_KEY,
		Endpoint:  c.S3_ENDPOINT,
		Region:    c.S3_REGION,
		Bucket:    c.S3_BUCKET,
	})

	if err != nil {
		probe.Logger().Error("failed to create content client", "error", err)
		return exitFailure
	}

	// CREATE CONTROLLERS
	fileController := filecontroller.New(metadataStore, contentClient)

	// CREATE HANDLERS
	fileHandler := filehandler.New(fileController)

	// CREATE SERVERS

	// Create gRPC server interceptor
	interceptor := grpctelemetry.NewServerInterceptor(probe, grpctelemetry.Options{
		ExcludeMethods: []string{
			// Standard gRPC health service methods
			"Check", "List", "Watch",
		},
		LogMetadata: grpctelemetry.MetadataConfig{
			// Only the gRPC metadata listed here is logged; redact any sensitive values.
			"authorization": grpctelemetry.Redact,
			"x-tenant-id":   grpctelemetry.Truncate,
		},
	})

	serviceAddr := fmt.Sprintf(":%d", c.ServicePort)
	fileServer := fileserver.New(serviceAddr, fileHandler, interceptor)

	// Register only checkers that tell whether this service itself can serve requests.
	// Do NOT register external dependencies (databases, other services, third-party APIs, etc.).
	//
	// If health checks included dependencies, a single outage would mark every service that depends on it,
	// directly or indirectly, as unhealthy. Those services would then be restarted or taken out of rotation,
	// which does not fix the outage and can turn it into a cascading failure or overload the remaining instances.
	//
	// Instead, handle an unavailable dependency at request time by returning a degraded response or a clear error.
	health.SetLogger(probe.Logger())
	health.SetTimeout(healthCheckTimeout)
	health.RegisterChecker(fileServer)

	// Create the system HTTP server, which exposes operational endpoints.
	//
	//   - Liveness always returns 200 OK: it only tells that the process is up.
	//   - Readiness runs the health checkers above to tell if the service can serve requests.
	//   - Metrics exposes the metrics collected by the telemetry probe.
	//
	// It listens on a separate port from the gRPC service.
	// These endpoints are unauthenticated and should not be exposed publicly.
	systemAddr := fmt.Sprintf(":%d", c.SystemPort)
	systemServer := systemserver.New(systemAddr, health.HandlerFunc(), probe.ServeHTTP)

	// Gracefully, connect the clients and start the servers
	// Gracefully, retry the lost connections
	// Gracefully, disconnect the clients and shutdown the servers on termination signals
	grace.SetLogger(probe.Logger())
	grace.SetGracePeriod(gracefulShutdownTimeout)
	grace.RegisterClient(metadataStore, contentClient)
	grace.RegisterServer(fileServer, systemServer)

	// Block until the service shuts down, then return the exit code:
	// zero after a graceful shutdown triggered by a termination signal, non-zero after a failure.
	return grace.StartAndWait(ctx)
}
