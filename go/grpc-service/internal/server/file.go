package server

import (
	"context"
	"fmt"
	"net"

	"github.com/neatplatform/mint/grace"
	"github.com/neatplatform/mint/health"
	"google.golang.org/grpc"

	grpctelemetry "github.com/neatplatform/mint/telemetry/grpc"
	grpchealth "google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"

	filev1 "grpc-service/gen/file/v1"
)

var (
	// Ensure the server can be managed by grace and checked by health.
	_ grace.Server   = (*FileServer)(nil)
	_ health.Checker = (*FileServer)(nil)
)

// FileServer is the file gRPC server, whose lifecycle is managed by the grace package.
// It also reports its own health to the health package.
type FileServer struct {
	addr   string
	file   *grpc.Server
	health *grpchealth.Server
}

// NewFileServer creates a file server, which listens on addr once started.
// The interceptor is applied to all unary and streaming calls.
func NewFileServer(addr string, fileService filev1.FileServiceServer, interceptor *grpctelemetry.ServerInterceptor) *FileServer {
	grpcServer := grpc.NewServer(
		grpc.UnaryInterceptor(interceptor.Unary()),
		grpc.StreamInterceptor(interceptor.Stream()),
	)

	// The health server reports SERVING by default.
	healthServer := grpchealth.NewServer()
	healthServer.SetServingStatus("", healthv1.HealthCheckResponse_NOT_SERVING)

	filev1.RegisterFileServiceServer(grpcServer, fileService)
	healthv1.RegisterHealthServer(grpcServer, healthServer)

	return &FileServer{
		addr:   addr,
		file:   grpcServer,
		health: healthServer,
	}
}

func (s *FileServer) String() string {
	return "file-server"
}

func (s *FileServer) ListenAndServe() error {
	l, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}

	// Once Serve returns, for any reason, the server no longer accepts requests.
	s.health.SetServingStatus("", healthv1.HealthCheckResponse_SERVING)
	defer s.health.Shutdown()

	return s.file.Serve(l)
}

func (s *FileServer) Shutdown(ctx context.Context) error {
	// Report NOT_SERVING before draining.
	s.health.Shutdown()

	done := make(chan struct{})

	go func() {
		s.file.GracefulStop()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		s.file.Stop()
		return fmt.Errorf("cannot shut down grpc server: %w", ctx.Err())
	}
}

// CheckHealth reports whether the server is accepting requests.
// It does not check dependencies.
func (s *FileServer) CheckHealth(ctx context.Context) error {
	resp, err := s.health.Check(ctx, &healthv1.HealthCheckRequest{})
	if err != nil {
		return fmt.Errorf("cannot check grpc server health: %w", err)
	}

	if status := resp.GetStatus(); status != healthv1.HealthCheckResponse_SERVING {
		return fmt.Errorf("grpc server is not serving: %s", status)
	}

	return nil
}
