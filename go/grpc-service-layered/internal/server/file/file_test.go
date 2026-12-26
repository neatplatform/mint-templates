package file

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/neatplatform/mint/telemetry"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	grpctelemetry "github.com/neatplatform/mint/telemetry/grpc"
	grpchealth "google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"

	filev1 "grpc-service-layered/gen/file/v1"
	filehandler "grpc-service-layered/internal/handler/file"
)

func TestNew(t *testing.T) {
	tests := []struct {
		name        string
		addr        string
		handler     filehandler.Handler
		interceptor *grpctelemetry.ServerInterceptor
	}{
		{
			name:    "Success",
			addr:    ":8080",
			handler: &filev1.UnimplementedFileServiceServer{},
			interceptor: grpctelemetry.NewServerInterceptor(
				telemetry.NewNoopProbe(),
				grpctelemetry.Options{},
			),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := New(tc.addr, tc.handler, tc.interceptor)

			fs, ok := s.(*fileServer)
			assert.True(t, ok)
			assert.Equal(t, tc.addr, fs.addr)

			// Both the file and health services are registered.
			services := fs.file.GetServiceInfo()
			assert.Len(t, services, 2)
			assert.Contains(t, services, filev1.FileService_ServiceDesc.ServiceName)
			assert.Contains(t, services, healthv1.Health_ServiceDesc.ServiceName)
		})
	}
}

func TestFileServer_String(t *testing.T) {
	s := &fileServer{}

	assert.Equal(t, "file-server", s.String())
}

func TestFileServer_ListenAndServe(t *testing.T) {
	t.Run("InvalidAddress", func(t *testing.T) {
		s := newFileServer(t, "127.0.0.1:invalid")

		assert.EqualError(t, s.ListenAndServe(), "listen tcp: lookup tcp/invalid: unknown port")
		assert.EqualError(t, s.CheckHealth(t.Context()), "grpc server is not serving: NOT_SERVING")
	})

	t.Run("AddressInUse", func(t *testing.T) {
		addr := listen(t).Addr().String()
		s := newFileServer(t, addr)

		assert.ErrorContains(t, s.ListenAndServe(), "bind: address already in use")
		assert.EqualError(t, s.CheckHealth(t.Context()), "grpc server is not serving: NOT_SERVING")
	})

	t.Run("AlreadyStopped", func(t *testing.T) {
		s := newFileServer(t, "127.0.0.1:0")
		s.file.Stop()

		assert.EqualError(t, s.ListenAndServe(), "grpc: the server has been stopped")
		assert.EqualError(t, s.CheckHealth(t.Context()), "grpc server is not serving: NOT_SERVING")
	})

	t.Run("Success", func(t *testing.T) {
		s, cc, errCh := startFileServer(t)

		ctx, cancel := context.WithTimeout(t.Context(), timeout)
		defer cancel()

		// The call waits until the server accepts connections.
		resp, err := healthv1.NewHealthClient(cc).Check(ctx, &healthv1.HealthCheckRequest{}, grpc.WaitForReady(true))
		require.NoError(t, err)
		assert.Equal(t, healthv1.HealthCheckResponse_SERVING, resp.GetStatus())

		// The server should report as serving while it accepts connections.
		assert.NoError(t, s.CheckHealth(ctx))

		// Stopping the server should make ListenAndServe return without an error.
		s.file.Stop()

		select {
		case err := <-errCh:
			assert.NoError(t, err)
		case <-ctx.Done():
			require.FailNow(t, "ListenAndServe did not return after the server stopped")
		}

		// The server should report as not serving once ListenAndServe returns.
		assert.Error(t, s.CheckHealth(t.Context()))
	})
}

func TestFileServer_Shutdown(t *testing.T) {
	t.Run("NotStarted", func(t *testing.T) {
		s := newFileServer(t, "127.0.0.1:0")

		assert.NoError(t, s.Shutdown(t.Context()))
		assert.EqualError(t, s.CheckHealth(t.Context()), "grpc server is not serving: NOT_SERVING")
	})

	t.Run("ContextDone", func(t *testing.T) {
		s, cc, errCh := startFileServer(t)

		ctx, cancel := context.WithTimeout(t.Context(), timeout)
		defer cancel()

		// The health stream stays in flight, so the server cannot stop gracefully.
		stream, err := healthv1.NewHealthClient(cc).Watch(ctx, &healthv1.HealthCheckRequest{}, grpc.WaitForReady(true))
		require.NoError(t, err)

		resp, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, healthv1.HealthCheckResponse_SERVING, resp.GetStatus())

		shutdownCtx, cancelShutdown := context.WithCancel(ctx)
		cancelShutdown()

		err = s.Shutdown(shutdownCtx)
		assert.ErrorIs(t, err, context.Canceled)
		assert.EqualError(t, err, "cannot shut down grpc server: context canceled")
		assert.EqualError(t, s.CheckHealth(ctx), "grpc server is not serving: NOT_SERVING")

		// The server should stop forcefully.
		select {
		case err := <-errCh:
			assert.NoError(t, err)
		case <-ctx.Done():
			require.FailNow(t, "ListenAndServe did not return after the server stopped")
		}

		// The in-flight stream should be terminated by the forceful stop.
		// A final NOT_SERVING update may arrive first.
		for err = nil; err == nil; {
			_, err = stream.Recv()
		}

		assert.Equal(t, codes.Unavailable, status.Code(err))
	})
}

func TestFileServer_CheckHealth(t *testing.T) {
	withStatus := func(status healthv1.HealthCheckResponse_ServingStatus) *grpchealth.Server {
		h := grpchealth.NewServer()
		h.SetServingStatus("", status)
		return h
	}

	tests := []struct {
		name          string
		s             *fileServer
		expectedError string
	}{
		{
			name: "CheckFails",
			s: &fileServer{
				health: &grpchealth.Server{},
			},
			expectedError: "cannot check grpc server health: rpc error: code = NotFound desc = unknown service",
		},
		{
			name: "UnknownStatus",
			s: &fileServer{
				health: withStatus(healthv1.HealthCheckResponse_UNKNOWN),
			},
			expectedError: "grpc server is not serving: UNKNOWN",
		},
		{
			name: "Success",
			s: &fileServer{
				health: withStatus(healthv1.HealthCheckResponse_SERVING),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.s.CheckHealth(t.Context())

			if tc.expectedError == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

// -------------------------------------------------- Test Helpers --------------------------------------------------

const timeout = 5 * time.Second

// listen starts listening on a free local port.
func listen(t *testing.T) net.Listener {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = l.Close()
	})

	return l
}

// newFileServer creates a file server with an unimplemented handler and no-op telemetry.
func newFileServer(t *testing.T, addr string) *fileServer {
	t.Helper()

	handler := &filev1.UnimplementedFileServiceServer{}
	interceptor := grpctelemetry.NewServerInterceptor(
		telemetry.NewNoopProbe(),
		grpctelemetry.Options{},
	)

	s, ok := New(addr, handler, interceptor).(*fileServer)
	require.True(t, ok)

	t.Cleanup(s.file.Stop)

	return s
}

// startFileServer starts a file server on a free local port and returns it with a client connection to it.
// The server may not be accepting connections yet, so the first call should wait for it to be ready.
// The returned channel receives the result of ListenAndServe.
func startFileServer(t *testing.T) (*fileServer, *grpc.ClientConn, <-chan error) {
	// Pick a free port and release it.
	l := listen(t)
	addr := l.Addr().String()
	require.NoError(t, l.Close())

	s := newFileServer(t, addr)

	// The server should report as not serving until it is started.
	assert.Error(t, s.CheckHealth(t.Context()))

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.ListenAndServe()
	}()

	cc, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = cc.Close()
	})

	return s, cc, errCh
}
