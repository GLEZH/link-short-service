package auth

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type headerStream struct {
	grpc.ServerTransportStream
	header metadata.MD
}

func (s *headerStream) SetHeader(md metadata.MD) error {
	s.header = metadata.Join(s.header, md)
	return nil
}

func TestUnaryInterceptor(t *testing.T) {
	manager := NewManager("test-secret")
	token, err := manager.BuildToken("owner")
	if err != nil {
		t.Fatal(err)
	}
	wrongToken, err := NewManager("other-secret").BuildToken("owner")
	if err != nil {
		t.Fatal(err)
	}
	emptyToken, err := manager.BuildToken("")
	if err != nil {
		t.Fatal(err)
	}
	expiredToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour))},
		UserID:           "owner",
	}).SignedString([]byte("test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		values  []string
		want    codes.Code
		newUser bool
	}{
		{name: "Bearer token", values: []string{"Bearer " + token}, want: codes.OK},
		{name: "raw token", values: []string{token}, want: codes.OK},
		{name: "case insensitive scheme", values: []string{"bearer " + token}, want: codes.OK},
		{name: "missing", want: codes.OK, newUser: true},
		{name: "empty", values: []string{""}, want: codes.OK, newUser: true},
		{name: "invalid", values: []string{"invalid"}, want: codes.OK, newUser: true},
		{name: "wrong scheme", values: []string{"Basic " + token}, want: codes.OK, newUser: true},
		{name: "multiple values", values: []string{token, token}, want: codes.OK, newUser: true},
		{name: "wrong signature", values: []string{wrongToken}, want: codes.OK, newUser: true},
		{name: "expired", values: []string{expiredToken}, want: codes.OK, newUser: true},
		{name: "missing user", values: []string{emptyToken}, want: codes.Unauthenticated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stream := &headerStream{}
			ctx := metadata.NewIncomingContext(context.Background(), metadata.MD{MetadataKey: tt.values})
			ctx = grpc.NewContextWithServerTransportStream(ctx, stream)
			var gotUserID string
			response, err := manager.UnaryInterceptor(ctx, "request", &grpc.UnaryServerInfo{}, func(ctx context.Context, req any) (any, error) {
				gotUserID, _ = UserIDFromContext(ctx)
				return req, nil
			})
			if status.Code(err) != tt.want {
				t.Fatalf("error = %v, want code %v", err, tt.want)
			}
			if tt.want != codes.OK {
				if gotUserID != "" {
					t.Errorf("handler called with user %q", gotUserID)
				}
				return
			}
			if response != "request" {
				t.Errorf("response = %v, want request", response)
			}
			issued := stream.header.Get(MetadataKey)
			if !tt.newUser {
				if gotUserID != "owner" {
					t.Errorf("user ID = %q, want owner", gotUserID)
				}
				if len(issued) != 0 {
					t.Errorf("issued token = %v, want none", issued)
				}
				return
			}
			if len(issued) != 1 || !strings.HasPrefix(issued[0], "Bearer ") {
				t.Fatalf("issued token = %v, want one Bearer token", issued)
			}
			issuedUserID, err := manager.ParseUserID(strings.TrimPrefix(issued[0], "Bearer "))
			if err != nil {
				t.Fatalf("ParseUserID(issued) error = %v", err)
			}
			if gotUserID == "" || gotUserID == "owner" || gotUserID != issuedUserID {
				t.Errorf("user ID = %q, issued for %q, want a new user", gotUserID, issuedUserID)
			}
		})
	}
}

func TestUnaryInterceptorWithoutStream(t *testing.T) {
	_, err := NewManager("test-secret").UnaryInterceptor(context.Background(), "request", &grpc.UnaryServerInfo{}, func(context.Context, any) (any, error) {
		t.Error("handler called without a way to return the token")
		return nil, nil
	})
	if status.Code(err) != codes.Internal {
		t.Errorf("error = %v, want Internal", err)
	}
}
