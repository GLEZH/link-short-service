package main

import (
	"net/http"
	"strings"

	"github.com/GLEZH/linkshrtservice/internal/auth"
	"github.com/GLEZH/linkshrtservice/internal/config"
	"github.com/GLEZH/linkshrtservice/internal/grpcserver"
	"github.com/GLEZH/linkshrtservice/internal/handler"
	"github.com/GLEZH/linkshrtservice/internal/service"
	"go.uber.org/zap"
	"google.golang.org/grpc"
)

// newServer creates the HTTP server that also serves gRPC on the same address
func newServer(cfg *config.Config, handlers *handler.Handler, shortener *service.Shortener, log *zap.SugaredLogger) (*http.Server, *grpc.Server, error) {
	manager := auth.NewManager(cfg.AuthSecret)
	rpcServer := grpcserver.New(shortener, manager, log)
	router := newRouter(handlers, log, manager, cfg.TrustedSubnet)
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(true)
	protocols.SetUnencryptedHTTP2(true)
	server := &http.Server{
		Addr:      cfg.ServerAddress,
		Protocols: protocols,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ProtoMajor == 2 && strings.HasPrefix(r.Header.Get("Content-Type"), "application/grpc") {
				rpcServer.ServeHTTP(w, r)
				return
			}
			router.ServeHTTP(w, r)
		}),
	}
	if cfg.EnableHTTPS {
		var err error
		server.TLSConfig, err = newTLSConfig(cfg.ServerAddress)
		if err != nil {
			rpcServer.Stop()
			return nil, nil, err
		}
	}
	return server, rpcServer, nil
}
