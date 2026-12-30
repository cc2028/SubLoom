package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestClientIP(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
		want       string
	}{
		{
			name:       "nginx xff through caddy loopback",
			remoteAddr: "127.0.0.1:43210",
			headers: map[string]string{
				"X-Forwarded-For": "203.0.113.10, 172.17.0.1",
			},
			want: "203.0.113.10",
		},
		{
			name:       "multi-hop cdn nginx caddy xff",
			remoteAddr: "127.0.0.1:43210",
			headers: map[string]string{
				"X-Forwarded-For": "198.51.100.7, 203.0.113.20, 172.17.0.1",
			},
			want: "203.0.113.20",
		},
		{
			name:       "only private xff falls back to X-Real-IP",
			remoteAddr: "127.0.0.1:43210",
			headers: map[string]string{
				"X-Forwarded-For": "172.17.0.1",
				"X-Real-IP":       "203.0.113.30",
			},
			want: "203.0.113.30",
		},
		{
			name:       "only X-Real-IP from docker bridge",
			remoteAddr: "172.17.0.1:50000",
			headers: map[string]string{
				"X-Real-IP": "203.0.113.40",
			},
			want: "203.0.113.40",
		},
		{
			name:       "CF-Connecting-IP fallback when no public XFF",
			remoteAddr: "127.0.0.1:43210",
			headers: map[string]string{
				"CF-Connecting-IP": "203.0.113.50",
			},
			want: "203.0.113.50",
		},
		{
			name:       "LAN client behind nginx returns leftmost LAN ip",
			remoteAddr: "127.0.0.1:43210",
			headers: map[string]string{
				"X-Forwarded-For": "192.168.1.88, 172.17.0.1",
			},
			want: "192.168.1.88",
		},
		{
			name:       "untrusted public peer cannot spoof headers",
			remoteAddr: "198.51.100.5:54321",
			headers: map[string]string{
				"X-Forwarded-For":  "8.8.8.8",
				"X-Real-IP":        "1.1.1.1",
				"CF-Connecting-IP": "9.9.9.9",
			},
			want: "198.51.100.5",
		},
		{
			name:       "direct loopback without headers",
			remoteAddr: "127.0.0.1:43210",
			headers:    nil,
			want:       "127.0.0.1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			if err := r.SetTrustedProxies(DefaultTrustedProxies()); err != nil {
				t.Fatalf("SetTrustedProxies failed: %v", err)
			}
			var got string
			r.GET("/test", func(c *gin.Context) {
				got = ClientIP(c)
				c.Status(http.StatusOK)
			})
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.RemoteAddr = tc.remoteAddr
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if got != tc.want {
				t.Errorf("ClientIP() = %q, want %q", got, tc.want)
			}
		})
	}
}
