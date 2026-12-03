package grpcserver

import (
	"context"
	"errors"
	"fmt"
	"testing"

	pb "github.com/GLEZH/linkshrtservice/api"
	"github.com/GLEZH/linkshrtservice/internal/auth"
	"github.com/GLEZH/linkshrtservice/internal/entity"
	"github.com/GLEZH/linkshrtservice/internal/service"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type failedStorage struct {
	err error
}

func (s failedStorage) Save(context.Context, entity.URL) (entity.URL, error) {
	return entity.URL{}, s.err
}

func (s failedStorage) SaveBatch(context.Context, []entity.URL) ([]entity.URL, error) {
	return nil, s.err
}

func (s failedStorage) Get(context.Context, string) (entity.URL, error) {
	return entity.URL{}, s.err
}

func (s failedStorage) GetByUserID(context.Context, string) ([]entity.URL, error) {
	return nil, s.err
}

func TestHandlerErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want codes.Code
	}{
		{name: "invalid URL", err: entity.NewInvalidURLError(), want: codes.InvalidArgument},
		{name: "not found", err: entity.NewURLNotFoundError("1"), want: codes.NotFound},
		{name: "deleted", err: entity.NewURLDeletedError("1"), want: codes.NotFound},
		{name: "unauthenticated", err: entity.NewUserIDNotFoundError(), want: codes.Unauthenticated},
		{name: "canceled", err: fmt.Errorf("get: %w", context.Canceled), want: codes.Canceled},
		{name: "deadline", err: fmt.Errorf("query: %w", context.DeadlineExceeded), want: codes.DeadlineExceeded},
		{name: "storage error", err: errors.New("private database details"), want: codes.Internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &Handler{shortener: service.New("http://localhost:8080", failedStorage{err: tt.err}, nil), log: zap.NewNop().Sugar()}
			ctx := auth.WithUserID(context.Background(), "owner")
			shorten := pb.URLShortenRequest_builder{Url: "https://example.com"}.Build()
			expand := pb.URLExpandRequest_builder{Id: "1"}.Build()
			_, shortenErr := h.ShortenURL(ctx, shorten)
			_, expandErr := h.ExpandURL(ctx, expand)
			_, listErr := h.ListUserURLs(ctx, pb.ListUserURLsRequest_builder{}.Build())
			for _, err := range []error{shortenErr, expandErr, listErr} {
				if status.Code(err) != tt.want {
					t.Errorf("error = %v, want code %v", err, tt.want)
				}
				if tt.want == codes.Internal && status.Convert(err).Message() != "internal server error" {
					t.Errorf("error exposes storage details: %v", err)
				}
			}
		})
	}
}
