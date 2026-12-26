// Package system implements the HTTP server that exposes operational endpoints:
// liveness, readiness, and metrics.
package system

import (
	"net/http"
	"time"

	"github.com/neatplatform/mint/grace"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	writeTimeout      = 10 * time.Second
	idleTimeout       = 60 * time.Second
)

// Server is the system HTTP server, whose lifecycle is managed by the grace package.
type Server interface {
	grace.Server
}

type systemServer struct {
	*http.Server
}

// New creates the system server, which listens on addr once started.
func New(addr string, health, metric http.HandlerFunc) Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /live", live)
	mux.HandleFunc("GET /ready", health)
	mux.HandleFunc("GET /metrics", metric)

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}

	return &systemServer{
		Server: server,
	}
}

func live(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (s *systemServer) String() string {
	return "system-server"
}
