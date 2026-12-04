package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	pb "github.com/GLEZH/linkshrtservice/api"
	"github.com/GLEZH/linkshrtservice/internal/auth"
	"github.com/GLEZH/linkshrtservice/internal/config"
	"github.com/GLEZH/linkshrtservice/internal/entity"
	"github.com/GLEZH/linkshrtservice/internal/handler"
	"github.com/GLEZH/linkshrtservice/internal/repository"
	"github.com/GLEZH/linkshrtservice/internal/service"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type mixedTestServer struct {
	server *http.Server
	client pb.ShortenerServiceClient
	http   *http.Client
	url    string
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

func startMixedTestServer(t *testing.T, storage handler.URLStorage, enableTLS bool, timeout time.Duration) *mixedTestServer {
	t.Helper()
	log := zap.NewNop().Sugar()
	cfg := &config.Config{
		ServerAddress: "127.0.0.1:0", BaseURL: "http://short.example.com",
		AuthSecret: "test-secret", EnableHTTPS: enableTLS,
	}
	shortener := service.New(cfg.BaseURL, storage, nil)
	handlers := handler.NewWithService(shortener, storage, log, nil)
	t.Cleanup(func() { _ = handlers.Close() })
	server, rpcServer, err := newServer(cfg, handlers, shortener, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rpcServer.GracefulStop)
	addresses := make(chan string, 1)
	server.BaseContext = func(listener net.Listener) context.Context {
		addresses <- listener.Addr().String()
		return context.Background()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &mixedTestServer{server: server, cancel: cancel, done: make(chan struct{})}
	go func() {
		s.err = runServer(ctx, server, timeout)
		close(s.done)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-s.done:
		case <-time.After(5 * time.Second):
			_ = server.Close()
			t.Error("server shutdown timed out")
		}
	})
	var address string
	select {
	case address = <-addresses:
	case <-s.done:
		t.Fatalf("server startup: %v", s.err)
	case <-time.After(5 * time.Second):
		t.Fatal("server startup timed out")
	}
	transport := &http.Transport{}
	var transportCredentials credentials.TransportCredentials = insecure.NewCredentials()
	s.url = "http://" + address
	if enableTLS {
		certificate, err := x509.ParseCertificate(server.TLSConfig.Certificates[0].Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		roots := x509.NewCertPool()
		roots.AddCert(certificate)
		transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
		transportCredentials = credentials.NewTLS(transport.TLSClientConfig.Clone())
		s.url = "https://" + address
	}
	t.Cleanup(transport.CloseIdleConnections)
	s.http = &http.Client{
		Transport: transport, Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(transportCredentials))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	s.client = pb.NewShortenerServiceClient(connection)
	return s
}

func TestHTTPAndGRPC(t *testing.T) {
	for _, enableTLS := range []bool{false, true} {
		name := "plaintext"
		if enableTLS {
			name = "TLS"
		}
		t.Run(name, func(t *testing.T) {
			storage := repository.NewURLStorage()
			s := startMixedTestServer(t, storage, enableTLS, 5*time.Second)
			response, err := s.http.Post(s.url+"/api/shorten", "application/json", strings.NewReader(`{"url":"https://example.com/http"}`))
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusCreated {
				t.Fatalf("HTTP shorten status = %d, want 201", response.StatusCode)
			}
			var httpShorten struct {
				Result string `json:"result"`
			}
			if err := json.NewDecoder(response.Body).Decode(&httpShorten); err != nil {
				t.Fatal(err)
			}
			var cookie *http.Cookie
			for _, item := range response.Cookies() {
				if item.Name == auth.CookieName {
					cookie = item
				}
			}
			if cookie == nil {
				t.Fatal("HTTP did not issue an authentication cookie")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			authCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+cookie.Value)
			list, err := s.client.ListUserURLs(authCtx, pb.ListUserURLsRequest_builder{}.Build())
			if err != nil {
				t.Fatal(err)
			}
			if len(list.GetUrl()) != 1 || list.GetUrl()[0].GetShortUrl() != httpShorten.Result || list.GetUrl()[0].GetOriginalUrl() != "https://example.com/http" {
				t.Fatalf("gRPC list of HTTP URLs = %v", list)
			}
			shorten := pb.URLShortenRequest_builder{Url: "  https://example.com/grpc  "}.Build()
			shortened, err := s.client.ShortenURL(authCtx, shorten)
			if err != nil {
				t.Fatal(err)
			}
			if shortened.GetResult() != "http://short.example.com/2" {
				t.Fatalf("gRPC short URL = %q", shortened.GetResult())
			}
			expand := pb.URLExpandRequest_builder{Id: "1"}.Build()
			expanded, err := s.client.ExpandURL(authCtx, expand)
			if err != nil || expanded.GetResult() != "https://example.com/http" {
				t.Fatalf("gRPC expansion of HTTP URL = %v, error = %v", expanded, err)
			}
			redirect, err := s.http.Get(s.url + "/2")
			if err != nil {
				t.Fatal(err)
			}
			defer redirect.Body.Close()
			_, _ = io.Copy(io.Discard, redirect.Body)
			if redirect.StatusCode != http.StatusTemporaryRedirect || redirect.Header.Get("Location") != "https://example.com/grpc" {
				t.Fatalf("HTTP expansion of gRPC URL: status = %d, location = %q", redirect.StatusCode, redirect.Header.Get("Location"))
			}
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"/api/user/urls", nil)
			if err != nil {
				t.Fatal(err)
			}
			request.AddCookie(cookie)
			httpList, err := s.http.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer httpList.Body.Close()
			var urls []struct {
				ShortURL string `json:"short_url"`
			}
			if err := json.NewDecoder(httpList.Body).Decode(&urls); err != nil {
				t.Fatal(err)
			}
			if httpList.StatusCode != http.StatusOK || len(urls) != 2 || urls[1].ShortURL != shortened.GetResult() {
				t.Fatalf("HTTP list of shared URLs = %v, status = %d", urls, httpList.StatusCode)
			}
			otherToken, err := auth.NewManager("test-secret").BuildToken("other-user")
			if err != nil {
				t.Fatal(err)
			}
			otherCtx := metadata.AppendToOutgoingContext(ctx, "authorization", otherToken)
			otherList, err := s.client.ListUserURLs(otherCtx, pb.ListUserURLsRequest_builder{}.Build())
			if err != nil || len(otherList.GetUrl()) != 0 {
				t.Fatalf("another user's list = %v, error = %v", otherList, err)
			}
			_, err = s.client.ShortenURL(authCtx, shorten)
			if status.Code(err) != codes.AlreadyExists {
				t.Fatalf("duplicate error = %v, want AlreadyExists", err)
			}
			details := status.Convert(err).Details()
			if len(details) != 1 {
				t.Fatalf("duplicate details = %v, want existing short URL", details)
			}
			if detail, ok := details[0].(*pb.URLShortenResponse); !ok || detail.GetResult() != shortened.GetResult() {
				t.Fatalf("duplicate details = %v", details)
			}
			anonymousExpanded, err := s.client.ExpandURL(ctx, expand)
			if err != nil || anonymousExpanded.GetResult() != "https://example.com/http" {
				t.Fatalf("anonymous expansion = %v, error = %v", anonymousExpanded, err)
			}
			var header metadata.MD
			anonymous := pb.URLShortenRequest_builder{Url: "https://example.com/anonymous"}.Build()
			if _, err := s.client.ShortenURL(ctx, anonymous, grpc.Header(&header)); err != nil {
				t.Fatalf("anonymous shorten error = %v", err)
			}
			issued := header.Get(auth.MetadataKey)
			if len(issued) != 1 {
				t.Fatalf("issued authorization = %v, want one token", issued)
			}
			anonymousCtx := metadata.AppendToOutgoingContext(ctx, auth.MetadataKey, issued[0])
			anonymousList, err := s.client.ListUserURLs(anonymousCtx, pb.ListUserURLsRequest_builder{}.Build())
			if err != nil || len(anonymousList.GetUrl()) != 1 || anonymousList.GetUrl()[0].GetOriginalUrl() != anonymous.GetUrl() {
				t.Fatalf("list of the issued user = %v, error = %v", anonymousList, err)
			}
			emptyUserToken, err := auth.NewManager("test-secret").BuildToken("")
			if err != nil {
				t.Fatal(err)
			}
			emptyUserCtx := metadata.AppendToOutgoingContext(ctx, auth.MetadataKey, emptyUserToken)
			if _, err := s.client.ListUserURLs(emptyUserCtx, pb.ListUserURLsRequest_builder{}.Build()); status.Code(err) != codes.Unauthenticated {
				t.Errorf("token without user error = %v, want Unauthenticated", err)
			}
			_, err = s.client.ShortenURL(authCtx, pb.URLShortenRequest_builder{}.Build())
			if status.Code(err) != codes.InvalidArgument {
				t.Errorf("empty URL error = %v, want InvalidArgument", err)
			}
			for _, tt := range []struct {
				id   string
				want codes.Code
			}{{id: "", want: codes.InvalidArgument}, {id: "missing", want: codes.NotFound}} {
				expand.SetId(tt.id)
				_, err := s.client.ExpandURL(authCtx, expand)
				if status.Code(err) != tt.want {
					t.Errorf("ExpandURL(%q) error = %v, want %v", tt.id, err, tt.want)
				}
			}
			owner, err := auth.NewManager("test-secret").ParseUserID(cookie.Value)
			if err != nil {
				t.Fatal(err)
			}
			if err := storage.DeleteBatch(ctx, owner, []string{"2"}); err != nil {
				t.Fatal(err)
			}
			expand.SetId("2")
			_, err = s.client.ExpandURL(authCtx, expand)
			if status.Code(err) != codes.NotFound {
				t.Errorf("deleted URL error = %v, want NotFound", err)
			}
		})
	}
}

type blockingGRPCStorage struct {
	*repository.URLStorage
	started chan struct{}
	release chan struct{}
}

func (s *blockingGRPCStorage) Get(ctx context.Context, id string) (entity.URL, error) {
	close(s.started)
	select {
	case <-s.release:
		return entity.URL{ID: id, OriginalURL: "https://example.com"}, nil
	case <-ctx.Done():
		return entity.URL{}, ctx.Err()
	}
}

func TestGRPCShutdown(t *testing.T) {
	for _, hung := range []bool{false, true} {
		name := "waits for active RPC"
		timeout := 5 * time.Second
		if hung {
			name = "stops hung RPC"
			timeout = 50 * time.Millisecond
		}
		t.Run(name, func(t *testing.T) {
			storage := &blockingGRPCStorage{URLStorage: repository.NewURLStorage(), started: make(chan struct{}), release: make(chan struct{})}
			s := startMixedTestServer(t, storage, false, timeout)
			token, err := auth.NewManager("test-secret").BuildToken("owner")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			ctx = metadata.AppendToOutgoingContext(ctx, "authorization", token)
			expand := pb.URLExpandRequest_builder{Id: "1"}.Build()
			requestErrors := make(chan error, 1)
			go func() {
				_, err := s.client.ExpandURL(ctx, expand)
				requestErrors <- err
			}()
			select {
			case <-storage.started:
			case <-ctx.Done():
				t.Fatal("RPC did not start")
			}
			shuttingDown := make(chan struct{})
			s.server.RegisterOnShutdown(func() { close(shuttingDown) })
			s.cancel()
			select {
			case <-shuttingDown:
			case <-ctx.Done():
				t.Fatal("shutdown did not start")
			}
			if !hung {
				select {
				case <-s.done:
					t.Fatal("server stopped with an active RPC")
				default:
				}
				close(storage.release)
			}
			select {
			case <-s.done:
				if hung && !errors.Is(s.err, context.DeadlineExceeded) {
					t.Errorf("shutdown error = %v, want deadline exceeded", s.err)
				}
				if !hung && s.err != nil {
					t.Errorf("shutdown error = %v", s.err)
				}
			case <-ctx.Done():
				t.Fatal("shutdown timed out")
			}
			select {
			case err := <-requestErrors:
				if (err != nil) != hung {
					t.Errorf("RPC error = %v, want failure = %v", err, hung)
				}
			case <-ctx.Done():
				t.Fatal("RPC did not finish")
			}
		})
	}
}
