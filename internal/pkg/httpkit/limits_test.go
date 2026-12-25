package httpkit

import (
	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/config"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLimits(t *testing.T) {
	r, h, _ := setup(t, config.CORS{})
	api := r.Group("/api", Limits(config.Server{MaxBodyBytes: 8, RequestTimeout: 20 * time.Millisecond}, h.Writer))
	api.POST("/", func(c *gin.Context) {
		var v struct{ Foo string }
		if bad := h.Validator.JSON(c, &v); bad != nil {
			h.InvalidParams(c, bad)
			return
		}
		h.Success(c, v)
	})
	api.GET("/", func(c *gin.Context) { <-c.Request.Context().Done(); h.Success(c, nil) })
	for _, n := range []int64{13, -1} {
		req := httptest.NewRequest("POST", "/api/", strings.NewReader(`{"foo":"bar"}`))
		req.ContentLength = n
		req.Header.Set("Accept-Language", "en")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 413 || !strings.Contains(w.Body.String(), "Request body too large") {
			t.Fatal(w.Code, w.Body)
		}
	}
	if w := request(r, "GET", "/api/", ""); w.Code != 504 {
		t.Fatal(w.Code, w.Body)
	}
	if w := request(r, "POST", "/api/", "{}"); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
}
