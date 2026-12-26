// Package file implements the gRPC server that exposes the file service,
// along with the standard gRPC health service.
package file

import (
	"context"
	"fmt"
	"net"

	"google.golang.org/grpc"

	"github.com/neatplatform/mint/grace"
	"github.com/neatplatform/mint/health"

	grpctelemetry "github.com/neatplatform/mint/telemetry/grpc"
	grpchealth "google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"

	filev1 "grpc-service-layered/gen/file/v1"
	filehandler "grpc-service-layered/internal/handler/file"
)

// Server is the file gRPC server, whose lifecycle is managed by the grace package.
// It also reports its own health to the health package.
type Server interface {
	grace.Server
	health.Checker
}

type fileServer struct {
	addr   string
	file   *grpc.Server
	health *grpchealth.Server
}

// New creates the file server, which listens on addr once started.
// The interceptor is applied to all unary and streaming calls.
func New(addr string, handler filehandler.Handler, interceptor *grpctelemetry.ServerInterceptor) Server {
	grpcServer := grpc.NewServer(
		grpc.UnaryInterceptor(interceptor.Unary()),
		grpc.StreamInterceptor(interceptor.Stream()),
	)

	// The health server reports SERVING by default.
	healthServer := grpchealth.NewServer()
	healthServer.SetServingStatus("", healthv1.HealthCheckResponse_NOT_SERVING)

	filev1.RegisterFileServiceServer(grpcServer, handler)
	healthv1.RegisterHealthServer(grpcServer, healthServer)

	return &fileServer{
		addr:   addr,
		file:   grpcServer,
		health: healthServer,
	}
}

func (s *fileServer) String() string {
	return "file-server"
}

func (s *fileServer) ListenAndServe() error {
	l, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}

	// Once Serve returns, for any reason, the server no longer accepts requests.
	s.health.SetServingStatus("", healthv1.HealthCheckResponse_SERVING)
	defer s.health.Shutdown()

	return s.file.Serve(l)
}

func (s *fileServer) Shutdown(ctx context.Context) error {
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
func (s *fileServer) CheckHealth(ctx context.Context) error {
	resp, err := s.health.Check(ctx, &healthv1.HealthCheckRequest{})
	if err != nil {
		return fmt.Errorf("cannot check grpc server health: %w", err)
	}

	if status := resp.GetStatus(); status != healthv1.HealthCheckResponse_SERVING {
		return fmt.Errorf("grpc server is not serving: %s", status)
	}

	return nil
}
