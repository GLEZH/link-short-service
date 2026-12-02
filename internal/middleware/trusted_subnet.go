package middleware

import (
	"net"
	"net/http"
)

// WithTrustedSubnet allows requests whose X-Real-IP belongs to the trusted subnet
func WithTrustedSubnet(next http.Handler, trustedSubnet string) http.Handler {
	_, subnet, err := net.ParseCIDR(trustedSubnet)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := net.ParseIP(r.Header.Get("X-Real-IP"))
		if err != nil || ip == nil || !subnet.Contains(ip) {
			w.WriteHeader(http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}
