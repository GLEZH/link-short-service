package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/GLEZH/linkshrtservice/internal/audit"
	"github.com/GLEZH/linkshrtservice/internal/auth"
	"github.com/GLEZH/linkshrtservice/internal/config"
	"github.com/GLEZH/linkshrtservice/internal/database"
	"github.com/GLEZH/linkshrtservice/internal/handler"
	"github.com/GLEZH/linkshrtservice/internal/middleware"
	"github.com/GLEZH/linkshrtservice/internal/repository"
	"github.com/GLEZH/linkshrtservice/internal/service"
	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"
)

// shutdownTimeout limits how long the server waits for active requests
const shutdownTimeout = 10 * time.Second

var (
	buildVersion string
	buildDate    string
	buildCommit  string
)

func main() {
	printBuildInfo(os.Stdout)

	cfg, err := config.New(os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}

	zapLogger, err := zap.NewDevelopment()
	if err != nil {
		log.Fatal(err)
	}
	defer zapLogger.Sync()

	sugar := zapLogger.Sugar()

	db, err := database.New(cfg.DatabaseDSN)
	if err != nil {
		sugar.Fatalw("init database", "error", err)
	}
	if db != nil {
		defer db.Close()
	}

	storage, closeStorage := newStorage(cfg, db, sugar)
	defer closeStorage()

	auditPublisher := audit.NewPublisher(sugar)
	defer func() {
		if err := auditPublisher.Close(); err != nil {
			sugar.Errorw("close audit publisher", "error", err)
		}
	}()

	if cfg.AuditFile != "" {
		fileObserver, err := audit.NewFileObserver(cfg.AuditFile)
		if err != nil {
			sugar.Fatalw("init audit file", "error", err)
		}
		auditPublisher.Subscribe(fileObserver)
	}
	if cfg.AuditURL != "" {
		auditPublisher.Subscribe(audit.NewHTTPObserver(cfg.AuditURL, nil))
	}

	shortener := service.New(cfg.BaseURL, storage, auditPublisher)
	handlers := handler.NewWithService(shortener, storage, sugar, db)
	defer func() {
		if err := handlers.Close(); err != nil {
			sugar.Errorw("close handlers", "error", err)
		}
	}()

	sugar.Infow(
		"starting server",
		"addr", cfg.ServerAddress,
		"file_storage_path", cfg.FileStoragePath,
		"database_configured", cfg.DatabaseDSN != "",
		"enable_https", cfg.EnableHTTPS,
	)

	server, rpcServer, err := newServer(cfg, handlers, shortener, sugar)
	if err != nil {
		sugar.Errorw("init server", "error", err)
		return
	}
	defer rpcServer.GracefulStop()
	shutdownCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGQUIT)
	defer stop()

	if err = runServer(shutdownCtx, server, shutdownTimeout); err != nil {
		sugar.Errorw("run server", "error", err)
	}
}

func printBuildInfo(w io.Writer) {
	fmt.Fprintf(w, "Build version: %s\n", buildValue(buildVersion))
	fmt.Fprintf(w, "Build date: %s\n", buildValue(buildDate))
	fmt.Fprintf(w, "Build commit: %s\n", buildValue(buildCommit))
}

func buildValue(value string) string {
	if value == "" {
		return "N/A"
	}

	return value
}

func runServer(ctx context.Context, server *http.Server, timeout time.Duration) error {
	serverErrors := make(chan error, 1)
	go func() {
		if server.TLSConfig != nil {
			serverErrors <- server.ListenAndServeTLS("", "")
			return
		}
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		// The signal stops accepting connections without cancelling active requests
		timeoutCtx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := server.Shutdown(timeoutCtx); err != nil {
			// Hung connections are dropped so the caller can still save data
			if closeErr := server.Close(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
			return fmt.Errorf("shutdown server: %w", err)
		}

		err := <-serverErrors
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func newStorage(cfg *config.Config, db *database.DB, sugar *zap.SugaredLogger) (handler.URLStorage, func()) {
	if cfg.DatabaseDSN != "" {
		if err := db.Migrate(); err != nil {
			sugar.Fatalw("run migrations", "error", err)
		}
		return repository.NewDatabaseURLStorage(db.SQLDB()), func() {}
	}

	if cfg.FileStoragePath != "" {
		storage, err := repository.New(cfg.FileStoragePath)
		if err != nil {
			sugar.Fatalw("init file storage", "error", err)
		}
		return storage, func() {
			if err := storage.Close(); err != nil {
				sugar.Errorw("close file storage", "error", err)
			}
		}
	}

	return repository.NewURLStorage(), func() {}
}

func newRouter(handlers *handler.Handler, sugar *zap.SugaredLogger, authManager *auth.Manager, trustedSubnet string) http.Handler {
	router := chi.NewRouter()

	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	})

	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	})

	if trustedSubnet == "" {
		router.Get("/api/internal/stats", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		})
	} else {
		router.With(middleware.WithTrustedSubnet(trustedSubnet)).Get("/api/internal/stats", handlers.GetStats)
	}
	router.Group(func(router chi.Router) {
		router.Use(authManager.WithAuth)
		router.Post("/", handlers.ShortenURL)
		router.Post("/api/shorten", handlers.ShortenURLJSON)
		router.Post("/api/shorten/batch", handlers.ShortenURLBatch)
		router.Get("/api/user/urls", handlers.GetUserURLs)
		router.Delete("/api/user/urls", handlers.DeleteUserURLs)
		router.Get("/ping", handlers.PingDB)
		router.Get("/{id}", handlers.GetURL)
	})

	return middleware.WithLogging(middleware.WithGzip(router), sugar)
}
