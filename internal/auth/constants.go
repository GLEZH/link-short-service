package auth

import "time"

const (
	// CookieName is the authentication cookie name
	CookieName = "auth_token"
	// MetadataKey is the gRPC metadata key that carries the authentication token
	MetadataKey = "authorization"
	tokenTTL    = 365 * 24 * time.Hour
)
