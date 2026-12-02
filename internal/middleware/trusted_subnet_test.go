package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWithTrustedSubnet(t *testing.T) {
	tests := []struct {
		name   string
		subnet string
		ip     string
		want   int
	}{
		{name: "IPv4 inside", subnet: "192.168.1.0/24", ip: "192.168.1.10", want: http.StatusOK},
		{name: "IPv4 outside", subnet: "192.168.1.0/24", ip: "192.168.2.10", want: http.StatusForbidden},
		{name: "network address", subnet: "192.168.1.0/24", ip: "192.168.1.0", want: http.StatusOK},
		{name: "last address", subnet: "192.168.1.0/24", ip: "192.168.1.255", want: http.StatusOK},
		{name: "single host", subnet: "192.168.1.10/32", ip: "192.168.1.11", want: http.StatusForbidden},
		{name: "IPv6 inside", subnet: "2001:db8::/32", ip: "2001:db8::1", want: http.StatusOK},
		{name: "IPv6 outside", subnet: "2001:db8::/32", ip: "2001:db9::1", want: http.StatusForbidden},
		{name: "different address family", subnet: "192.168.1.0/24", ip: "2001:db8::1", want: http.StatusForbidden},
		{name: "empty subnet", ip: "192.168.1.10", want: http.StatusForbidden},
		{name: "invalid subnet", subnet: "invalid", ip: "192.168.1.10", want: http.StatusForbidden},
		{name: "missing header", subnet: "192.168.1.0/24", want: http.StatusForbidden},
		{name: "invalid header", subnet: "192.168.1.0/24", ip: "invalid", want: http.StatusForbidden},
		{name: "header with port", subnet: "192.168.1.0/24", ip: "192.168.1.10:8080", want: http.StatusForbidden},
		{name: "multiple addresses", subnet: "192.168.1.0/24", ip: "192.168.1.10, 192.168.1.11", want: http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				w.WriteHeader(http.StatusOK)
			})
			request := httptest.NewRequest(http.MethodGet, "/api/internal/stats", nil)
			request.Header.Set("X-Real-IP", tt.ip)
			request.Header.Set("X-Forwarded-For", "192.168.1.10")
			request.RemoteAddr = "192.168.1.10:12345"
			recorder := httptest.NewRecorder()
			WithTrustedSubnet(next, tt.subnet).ServeHTTP(recorder, request)
			if recorder.Code != tt.want {
				t.Errorf("status = %d, want %d", recorder.Code, tt.want)
			}
			if called != (tt.want == http.StatusOK) {
				t.Errorf("handler called = %v, want %v", called, tt.want == http.StatusOK)
			}
		})
	}
}
