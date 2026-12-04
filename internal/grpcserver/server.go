package grpcserver

import (
	"context"
	"time"

	pb "github.com/GLEZH/linkshrtservice/api"
	"github.com/GLEZH/linkshrtservice/internal/auth"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

// New creates a gRPC server with authentication and request logging
func New(shortener Shortener, manager *auth.Manager, log *zap.SugaredLogger) *grpc.Server {
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(
		loggingInterceptor(log),
		manager.UnaryInterceptor,
	))
	pb.RegisterShortenerServiceServer(server, &Handler{shortener: shortener, log: log})
	return server
}

func loggingInterceptor(log *zap.SugaredLogger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		response, err := handler(ctx, req)
		if log != nil {
			log.Infow("gRPC request handled", "method", info.FullMethod, "duration", time.Since(start), "code", status.Code(err).String())
		}
		return response, err
	}
}
