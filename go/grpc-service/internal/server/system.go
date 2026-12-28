package server

import (
	"net/http"
	"time"

	"github.com/neatplatform/mint/grace"
)

// Ensure the server can be managed by grace.
var _ grace.Server = (*SystemServer)(nil)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	writeTimeout      = 10 * time.Second
	idleTimeout       = 60 * time.Second
)

// SystemServer is the HTTP server that exposes operational endpoints: liveness, readiness, and metrics.
// Its lifecycle is managed by the grace package.
type SystemServer struct {
	*http.Server
}

// NewSystemServer creates a system server, which listens on addr once started.
func NewSystemServer(addr string, health, metric http.HandlerFunc) *SystemServer {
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

	return &SystemServer{
		Server: server,
	}
}

func live(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (s *SystemServer) String() string {
	return "system-server"
}
