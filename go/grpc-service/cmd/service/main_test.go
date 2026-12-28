package main

import (
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/neatplatform/mint/grace"
	"github.com/neatplatform/mint/telemetry"
)

func TestRun(t *testing.T) {
	t.Run("OTLPGRPCEndpoint", func(t *testing.T) {
		restoreConfig(t)

		t.Setenv("OTLP_GRPC_ENDPOINT", "localhost:4317")
		t.Setenv("OTLP_HTTP_ENDPOINT", "")

		code := run()

		_, span := telemetry.GetProbe().Tracer().Start(t.Context(), "test")
		defer span.End()

		assert.Equal(t, exitFailure, code)
		assert.True(t, span.SpanContext().IsValid())
	})

	t.Run("OTLPHTTPEndpoint", func(t *testing.T) {
		restoreConfig(t)

		t.Setenv("OTLP_GRPC_ENDPOINT", "")
		t.Setenv("OTLP_HTTP_ENDPOINT", "localhost:4318")

		code := run()

		_, span := telemetry.GetProbe().Tracer().Start(t.Context(), "test")
		defer span.End()

		assert.Equal(t, exitFailure, code)
		assert.True(t, span.SpanContext().IsValid())
	})

	t.Run("InvalidPostgresConfig", func(t *testing.T) {
		restoreConfig(t)

		t.Setenv("POSTGRES_HOST", "")
		t.Setenv("POSTGRES_PORT", "")
		t.Setenv("POSTGRES_USER", "")
		t.Setenv("POSTGRES_PASSWORD", "")
		t.Setenv("POSTGRES_DATABASE", "")

		var code int
		logs := captureStdout(t, func() {
			code = run()
		})

		assert.Equal(t, exitFailure, code)
		assert.Contains(t, logs, "failed to create metadata client")
	})

	t.Run("InvalidS3Config", func(t *testing.T) {
		restoreConfig(t)

		// Provide a valid Postgres configuration.
		t.Setenv("POSTGRES_HOST", "localhost")
		t.Setenv("POSTGRES_PORT", "5432")
		t.Setenv("POSTGRES_USER", "user")
		t.Setenv("POSTGRES_PASSWORD", "pass")
		t.Setenv("POSTGRES_DATABASE", "db")

		t.Setenv("S3_ACCESS_KEY", "")
		t.Setenv("S3_SECRET_KEY", "")
		t.Setenv("S3_ENDPOINT", "")
		t.Setenv("S3_REGION", "")
		t.Setenv("S3_BUCKET", "")

		var code int
		logs := captureStdout(t, func() {
			code = run()
		})

		assert.Equal(t, exitFailure, code)
		assert.Contains(t, logs, "failed to create content client")
	})

	t.Run("ClientConnectionFailure", func(t *testing.T) {
		restoreConfig(t)

		// Fail on the first connection attempt instead of retrying with exponential backoff.
		grace.SetMaxRetry(0)
		t.Cleanup(func() {
			grace.SetMaxRetry(5) // The grace package default
		})

		// Provide a valid Postgres configuration.
		t.Setenv("POSTGRES_HOST", "localhost")
		t.Setenv("POSTGRES_PORT", "5432")
		t.Setenv("POSTGRES_USER", "user")
		t.Setenv("POSTGRES_PASSWORD", "pass")
		t.Setenv("POSTGRES_DATABASE", "db")

		// Provide a valid S3 configuration.
		t.Setenv("S3_ACCESS_KEY", "access-key")
		t.Setenv("S3_SECRET_KEY", "secret-key")
		t.Setenv("S3_ENDPOINT", "127.0.0.1")
		t.Setenv("S3_REGION", "ca-central-1")
		t.Setenv("S3_BUCKET", "bucket")

		var code int
		logs := captureStdout(t, func() {
			code = run()
		})

		assert.Equal(t, exitFailure, code)
		assert.Contains(t, logs, "Failed to connect client: metadata-client")
		assert.Contains(t, logs, "Failed to connect client: content-client")
		assert.Contains(t, logs, "Client gracefully disconnected: metadata-client")
		assert.Contains(t, logs, "Client gracefully disconnected: content-client")
		assert.Contains(t, logs, "Gracefully Terminated!")
	})
}

// -------------------------------------------------- Test Helpers --------------------------------------------------

// restoreConfig restores the package-level configuration after the test.
func restoreConfig(t *testing.T) {
	t.Helper()

	orig := c
	t.Cleanup(func() {
		c = orig
	})
}

// captureStdout runs f and returns everything written to the standard output while it runs.
// The telemetry probe's logger captures os.Stdout when the probe is created, so it must be replaced before calling run.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()

	r, w, err := os.Pipe()
	require.NoError(t, err)

	orig := os.Stdout
	os.Stdout = w

	// Drain the pipe concurrently while f runs.
	// A pipe only has a small buffer: once it is full, writes to w block until the buffer is read.
	// ReadAll returns when it reaches EOF, which happens once w is closed after f returns.
	out := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		out <- string(b)
	}()

	f()

	os.Stdout = orig
	require.NoError(t, w.Close())

	return <-out
}
