package middleware

import (
	"net"
	"net/http"
)

// WithTrustedSubnet allows requests whose X-Real-IP belongs to the trusted subnet
func WithTrustedSubnet(trustedSubnet string) func(http.Handler) http.Handler {
	_, subnet, err := net.ParseCIDR(trustedSubnet)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := net.ParseIP(r.Header.Get("X-Real-IP"))
			if err != nil || ip == nil || !subnet.Contains(ip) {
				w.WriteHeader(http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
