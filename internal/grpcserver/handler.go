package grpcserver

import (
	"context"
	"errors"

	pb "github.com/GLEZH/linkshrtservice/api"
	"github.com/GLEZH/linkshrtservice/internal/entity"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Shortener provides transport-independent URL operations
type Shortener interface {
	ShortenURL(context.Context, string) (string, error)
	ExpandURL(context.Context, string) (string, error)
	ListUserURLs(context.Context) ([]entity.URL, error)
	ShortURL(string) string
}

// Handler serves the gRPC URL shortener methods
type Handler struct {
	pb.UnimplementedShortenerServiceServer
	shortener Shortener
	log       *zap.SugaredLogger
}

var _ pb.ShortenerServiceServer = (*Handler)(nil)

// ShortenURL creates a short URL
func (h *Handler) ShortenURL(ctx context.Context, request *pb.URLShortenRequest) (*pb.URLShortenResponse, error) {
	result, err := h.shortener.ShortenURL(ctx, request.GetUrl())
	if err != nil {
		if errors.Is(err, entity.ErrURLAlreadyExists) {
			response := pb.URLShortenResponse_builder{Result: result}.Build()
			conflict, detailErr := status.New(codes.AlreadyExists, "url already exists").WithDetails(response)
			if detailErr != nil {
				return nil, h.statusError(detailErr)
			}
			return nil, conflict.Err()
		}
		return nil, h.statusError(err)
	}

	return pb.URLShortenResponse_builder{Result: result}.Build(), nil
}

// ExpandURL returns the original URL for a short ID
func (h *Handler) ExpandURL(ctx context.Context, request *pb.URLExpandRequest) (*pb.URLExpandResponse, error) {
	result, err := h.shortener.ExpandURL(ctx, request.GetId())
	if err != nil {
		return nil, h.statusError(err)
	}

	return pb.URLExpandResponse_builder{Result: result}.Build(), nil
}

// ListUserURLs returns URLs owned by the authenticated user
func (h *Handler) ListUserURLs(ctx context.Context, _ *pb.ListUserURLsRequest) (*pb.UserURLsResponse, error) {
	urls, err := h.shortener.ListUserURLs(ctx)
	if err != nil {
		return nil, h.statusError(err)
	}
	data := make([]*pb.URLData, 0, len(urls))
	for _, url := range urls {
		data = append(data, pb.URLData_builder{
			ShortUrl:    h.shortener.ShortURL(url.ID),
			OriginalUrl: url.OriginalURL,
		}.Build())
	}

	return pb.UserURLsResponse_builder{Url: data}.Build(), nil
}

func (h *Handler) statusError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request deadline exceeded")
	case errors.Is(err, entity.ErrInvalidURL):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, entity.ErrURLNotFound), errors.Is(err, entity.ErrURLDeleted):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, entity.ErrUserIDNotFound):
		return status.Error(codes.Unauthenticated, err.Error())
	default:
		if h.log != nil {
			h.log.Errorw("internal gRPC handler error", "error", err)
		}
		return status.Error(codes.Internal, "internal server error")
	}
}
