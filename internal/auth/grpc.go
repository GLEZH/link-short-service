package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/GLEZH/linkshrtservice/internal/entity"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// UnaryInterceptor adds user identity to each gRPC request context
//
// Like the HTTP middleware, it registers a new user when the token is missing
// or invalid and returns the new token in the authorization response header
func (m *Manager) UnaryInterceptor(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	userID, err := m.userIDFromMetadata(ctx)
	switch {
	case err == nil:
	case errors.Is(err, entity.ErrUserIDNotFound):
		return nil, status.Error(codes.Unauthenticated, "token has no user")
	default:
		var token string
		userID, token, err = m.newUserToken()
		if err != nil {
			return nil, status.Error(codes.Internal, "internal server error")
		}
		if err = grpc.SetHeader(ctx, metadata.Pairs(MetadataKey, "Bearer "+token)); err != nil {
			return nil, status.Error(codes.Internal, "internal server error")
		}
	}

	return handler(WithUserID(ctx, userID), req)
}

func (m *Manager) userIDFromMetadata(ctx context.Context) (string, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get(MetadataKey)
	if len(values) != 1 {
		return "", errors.New("authorization metadata must have one value")
	}
	fields := strings.Fields(values[0])
	switch {
	case len(fields) == 1:
		return m.ParseUserID(fields[0])
	case len(fields) == 2 && strings.EqualFold(fields[0], "Bearer"):
		return m.ParseUserID(fields[1])
	default:
		return "", errors.New("invalid authorization format")
	}
}
