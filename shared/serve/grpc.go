package serve

import (
	"context"
	"log/slog"
	"net"
	"time"

	"google.golang.org/grpc"
)

const MaxMessageBytes = 24 << 20

func GRPC(ctx context.Context, addr string, server *grpc.Server, log *slog.Logger) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			timer := time.AfterFunc(8*time.Second, server.Stop)
			defer timer.Stop()
			server.GracefulStop()
		case <-done:
		}
	}()
	log.Info("gRPC listening", "addr", listener.Addr())
	return server.Serve(listener)
}
