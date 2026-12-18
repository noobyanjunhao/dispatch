// Command netsim serves the satellite network simulator: REST + WebSocket on HTTP_ADDR
// (default :8080) and gRPC on GRPC_ADDR (default :9090).
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	pb "github.com/noobyanjunhao/dispatch/services/netsim/gen/netsim/v1"
	"github.com/noobyanjunhao/dispatch/services/netsim/internal/grpcapi"
	"github.com/noobyanjunhao/dispatch/services/netsim/internal/httpapi"
	"github.com/noobyanjunhao/dispatch/services/netsim/internal/sim"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	gin.SetMode(gin.ReleaseMode)

	httpAddr := env("HTTP_ADDR", ":8080")
	grpcAddr := env("GRPC_ADDR", ":9090")
	maxScenarios, _ := strconv.Atoi(env("MAX_SCENARIOS", "4"))
	manager := sim.NewManager(max(1, maxScenarios), os.Getenv("ORBIT_API_URL"))

	var ready atomic.Bool
	httpSrv := &http.Server{
		Addr:              httpAddr,
		Handler:           httpapi.New(manager, ready.Load),
		ReadHeaderTimeout: 10 * time.Second,
	}

	grpcSrv := grpc.NewServer()
	pb.RegisterSimulatorServer(grpcSrv, grpcapi.New(manager))
	healthSrv := health.NewServer()
	healthpb.RegisterHealthServer(grpcSrv, healthSrv)
	reflection.Register(grpcSrv)

	lis, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		slog.Error("grpc listen", "err", err)
		os.Exit(1)
	}
	go func() {
		slog.Info("grpc listening", "addr", grpcAddr)
		if err := grpcSrv.Serve(lis); err != nil {
			slog.Error("grpc serve", "err", err)
			os.Exit(1)
		}
	}()
	go func() {
		slog.Info("http listening", "addr", httpAddr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http serve", "err", err)
			os.Exit(1)
		}
	}()

	if v := os.Getenv("AUTOSTART_SCENARIO"); v == "true" {
		if s, err := manager.Create(context.Background(), sim.Config{}); err != nil {
			slog.Error("autostart scenario", "err", err)
		} else {
			slog.Info("autostarted default scenario", "id", s.ID)
		}
	}
	ready.Store(true)
	healthSrv.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	slog.Info("shutting down")
	ready.Store(false)
	healthSrv.Shutdown()
	manager.StopAll() // closes tick streams so WebSocket/gRPC handlers return
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	grpcSrv.GracefulStop()
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
