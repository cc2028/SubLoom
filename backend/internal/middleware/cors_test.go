package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestCORSMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. Explicit whitelist (test env)
	r := gin.New()
	r.Use(CORS("http://127.0.0.1:7902,http://localhost:7902"))
	r.GET("/api/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// Allowed origin preflight
	reqOpt := httptest.NewRequest(http.MethodOptions, "/api/health", nil)
	reqOpt.Header.Set("Origin", "http://127.0.0.1:7902")
	wOpt := httptest.NewRecorder()
	r.ServeHTTP(wOpt, reqOpt)
	if wOpt.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for preflight, got %d", wOpt.Code)
	}
	if got := wOpt.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:7902" {
		t.Fatalf("expected ACAO http://127.0.0.1:7902, got %q", got)
	}
	if got := wOpt.Header().Get("Access-Control-Allow-Headers"); got == "" {
		t.Fatalf("expected Access-Control-Allow-Headers to be set")
	}

	// Disallowed origin gets no ACAO header
	reqBad := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	reqBad.Header.Set("Origin", "https://evil.example.com")
	wBad := httptest.NewRecorder()
	r.ServeHTTP(wBad, reqBad)
	if got := wBad.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty ACAO for disallowed origin, got %q", got)
	}

	// 2. Wildcard (prod env)
	rWild := gin.New()
	rWild.Use(CORS("*"))
	rWild.GET("/sub/demo", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	reqWild := httptest.NewRequest(http.MethodGet, "/sub/demo", nil)
	reqWild.Header.Set("Origin", "https://sub.example.com")
	wWild := httptest.NewRecorder()
	rWild.ServeHTTP(wWild, reqWild)
	if got := wWild.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected wildcard ACAO *, got %q", got)
	}
}
